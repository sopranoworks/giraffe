package index

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sopranoworks/giraffe/internal/scanner"
)

// Stats summarises one Refresh call: the counts Refresh itself is
// positioned to know.
type Stats struct {
	Reused int // files whose stat matched their store record, left untouched this run

	// Dispatched counts files actually sent through lang.Extract this
	// run (named for exactly what it counts: a file the generic
	// module handles is dispatched
	// without ever being opened, so "files read" and "files dispatched"
	// are different numbers, and this is the second, not the first).
	Dispatched  int
	Warnings    []string // files that could not be extracted; skipped, not fatal
	RootProject string   // this root's own project name — the marker at its own top, or its basename

	// KeysWritten counts distinct bbolt keys the write transaction
	// actually touched — 0 on the fast path, where no transaction runs
	// at all. A change of a few files must write on the order of those
	// files' entries and postings, not the whole store.
	KeysWritten int
}

// Refresh brings root's store up to date with the current working tree
// and returns it, open, ready to query (entries are read
// through it lazily — All/Candidates — never materialized into a
// process-resident slice here). Caller closes it when done querying.
//
// Freshness is decided by stat — mtime and size — over the candidate set
// scanner.List already resolved, exactly as before; only what a
// hit or miss does next changed. When nothing at all
// needs to change — every extractable file's stat matches its store
// record, no file has appeared or disappeared, and the enumeration cache
// is still fresh — Refresh opens the existing store read-only and
// returns it untouched: no entry is decoded, no write transaction
// happens (the fast path).
//
// Anything else is a differential update, not a rewrite: only the files
// that actually changed have their own entries and trigram postings
// replaced, and only the files that are actually gone have theirs
// removed ("the write transaction contains the
// difference, not the corpus"). The one exception is a first run, a
// stale or unreadable store, or a stale enumeration cache (a marker's
// content can reassign projects without any extractable file's own stat
// moving) — those still rebuild the whole store from scratch, via the
// same differential mechanism with every scanned file treated as
// changed and nothing to remove (the discard-and-rebuild ethos:
// one mechanism, not a full-rewrite path kept separately in step).
//
// One process at a time writes a store (lock.go). A call that finds
// another one building waits for it, within ctx's time, and then reads
// what it built. The store returned is open for reading only, so that
// searches share it.
func Refresh(ctx context.Context, root string, scope scanner.Scope, assignments map[string]string) (*Store, Stats, error) {
	var lock *writerLock
	defer func() { lock.release() }()

	for {
		ro, ok, err := openStore(root, true)
		if err != nil && !errors.Is(err, errStoreBusy) {
			return nil, Stats{}, err
		}
		if ok {
			store, stats, again, err := update(ctx, root, scope, assignments, ro, &lock)
			if again {
				continue
			}
			return store, stats, err
		}
		// Nothing to read: a build is needed, or one is under way.
		// Either way the writer lock comes first, and with it in hand
		// the store is looked at again — whoever held it may have
		// built what is wanted here.
		if lock == nil {
			if lock, err = lockStore(ctx, root); err != nil {
				return nil, Stats{}, err
			}
			continue
		}
		if errors.Is(err, errStoreBusy) {
			wait, cancel := waiting(ctx)
			err := pause(wait)
			cancel()
			if err != nil {
				return nil, Stats{}, err
			}
			continue
		}
		return build(ctx, root, scope, assignments)
	}
}

// build makes root's store from nothing: a first run, or a stale or
// unreadable store being rebuilt whole. There is no prior store to
// read, so nothing needs the whole corpus's changes in memory at once
// — each file's contribution goes straight from the pipeline into the
// emptied store's batch, in path order, and is committed in bounded
// transactions (commitBatch), not in one transaction that holds the
// whole index as bbolt nodes at once. The caller holds the writer lock.
func build(ctx context.Context, root string, scope scanner.Scope, assignments map[string]string) (*Store, Stats, error) {
	wait, cancel := waiting(ctx)
	target, err := createStoreWaiting(wait, root)
	cancel()
	if err != nil {
		return nil, Stats{}, err
	}
	// A build that fails leaves the store without its complete mark,
	// which every later open treats as none.
	w := target.beginCommit(commitBulk)
	result, err := runPipeline(ctx, root, scope, nil, assignments, filepath.Base(root), w.add)
	if err != nil {
		w.abort()
		_ = target.Close()
		return nil, Stats{}, err
	}
	keysWritten, err := w.finish(cacheBlobs{enum: result.enumBlob, writeEnum: true, walk: result.walkBlob})
	if err != nil {
		_ = target.Close()
		return nil, Stats{}, err
	}
	store, err := reopen(ctx, root, target)
	if err != nil {
		return nil, Stats{}, err
	}
	return store, Stats{
		RootProject: result.rootProject,
		Warnings:    result.warnings,
		Dispatched:  result.dispatched,
		Reused:      result.unchanged,
		KeysWritten: keysWritten,
	}, nil
}

// reopen closes a store just written and opens it for reading, so that
// no search holds the exclusive lock while it answers. The writer lock,
// still held, keeps any build from starting in between.
func reopen(ctx context.Context, root string, written *Store) (*Store, error) {
	if err := written.Close(); err != nil {
		return nil, err
	}
	ctx, cancel := waiting(ctx)
	defer cancel()
	for {
		s, ok, err := openStore(root, true)
		if ok {
			return s, nil
		}
		if !errors.Is(err, errStoreBusy) {
			return nil, fmt.Errorf("reopen store: %w", cmp.Or(err, errors.New("it cannot be read back")))
		}
		if err := pause(ctx); err != nil {
			return nil, err
		}
	}
}

// update brings a readable store, open in ro, up to date. again is
// true when another process took the writer lock first: ro is closed,
// the lock is now held, and the caller starts over.
//
// While ro is open no process can write the store, so what the
// pipeline finds against it still holds once the writer lock is taken.
func update(ctx context.Context, root string, scope scanner.Scope, assignments map[string]string, ro *Store, lock **writerLock) (store *Store, stats Stats, again bool, err error) {
	keep := false
	defer func() {
		if !keep {
			_ = ro.Close()
		}
	}()

	// The pipeline (see pipeline.go) is Refresh's own concurrency
	// boundary: it enumerates, classifies, dispatches whatever actually
	// needs (re-)extraction through a fixed pool of extract workers,
	// and resolves markerDirs and this root's own project name. It
	// reads the store (classify, carryForward) for as long as it runs,
	// so the changes are collected first and written once it is closed
	// — the differential update, bounded by the change, not the corpus.
	var changes []fileChange
	collect := func(c fileChange) error {
		changes = append(changes, c)
		return nil
	}
	result, err := runPipeline(ctx, root, scope, ro, assignments, filepath.Base(root), collect)
	if err != nil {
		return nil, Stats{}, false, err
	}

	stats.RootProject = result.rootProject
	stats.Warnings = result.warnings
	stats.Dispatched = result.dispatched
	stats.Reused = result.unchanged

	// Every path the store already knows about that this call did not
	// see at all is gone — deleted, or newly excluded
	// ("entries belonging to deleted files: removed").
	var deletes []string
	for _, p := range ro.filePaths() {
		if !result.currentPaths[p] {
			deletes = append(deletes, p)
		}
	}

	// The zero-decode, zero-write fast path (extended
	// from "no entry decoded" to "no key touched at
	// all"): nothing about any file, or the enumeration cache, needs to
	// change, so the existing store is returned exactly as it was
	// opened. The one exception is what git was asked to say: it is
	// written down, when no one else is writing, so that the next call
	// need not ask again. That is not counted in KeysWritten.
	if len(changes) == 0 && len(deletes) == 0 {
		if old, _ := ro.walkBlob(); !result.asked || bytes.Equal(old, result.walkBlob) {
			keep = true
			return ro, stats, false, nil
		}
		if *lock == nil {
			if *lock, err = tryLock(root); err != nil || *lock == nil {
				keep = true
				return ro, stats, false, nil
			}
		}
		keep = true // closed by keepWalk
		store, err = keepWalk(ctx, root, ro, result.walkBlob)
		return store, stats, false, err
	}

	if *lock == nil {
		if *lock, err = tryLock(root); err != nil {
			return nil, Stats{}, false, err
		}
		if *lock == nil {
			_ = ro.Close()
			keep = true
			if *lock, err = lockStore(ctx, root); err != nil {
				return nil, Stats{}, false, err
			}
			return nil, Stats{}, true, nil
		}
	}

	_ = ro.Close()
	keep = true
	wait, cancel := waiting(ctx)
	defer cancel()
	target, err := openForWrite(wait, root)
	if err != nil {
		return nil, Stats{}, false, err
	}
	caches := cacheBlobs{enum: result.enumBlob, writeEnum: result.enumChanged, walk: result.walkBlob}
	keysWritten, err := target.commit(changes, deletes, caches, commitDifferential)
	if err != nil {
		_ = target.Close()
		return nil, Stats{}, false, err
	}
	stats.KeysWritten = keysWritten
	store, err = reopen(ctx, root, target)
	return store, stats, false, err
}

// keepWalk writes the walk cache alone and returns the store open for
// reading again. It does not wait for other readers: the cache saves
// the next call some work and nothing depends on it.
func keepWalk(ctx context.Context, root string, ro *Store, walk []byte) (*Store, error) {
	if err := ro.Close(); err != nil {
		return nil, err
	}
	brief, cancel := context.WithTimeout(ctx, lockPoll)
	defer cancel()
	target, err := openForWrite(brief, root)
	if err != nil {
		s, ok, openErr := openStore(root, true)
		if !ok {
			return nil, cmp.Or(openErr, err)
		}
		return s, nil
	}
	if _, err := target.commit(nil, nil, cacheBlobs{walk: walk}, commitDifferential); err != nil {
		_ = target.Close()
		return nil, err
	}
	return reopen(ctx, root, target)
}

// readLines reads root/Dir/name as a list of trimmed, non-empty lines
// with "#" comments removed, alongside each line's 1-based source line
// number (LoadExtensions' own malformed-assignment error names the file
// and the line, which requires knowing it — blank lines and comments are
// not renumbered away). A missing file returns no lines and no error —
// nothing configured yet is not a failure. A thin wrapper over
// readLinesAt for the common case (a file under this root's own Dir);
// LoadExtensions' global layer is not under any project root at all, so
// it calls readLinesAt directly.
//
// Shared by LoadExtensions and LoadRoots: both are "a small list of
// strings in a .giraffe/ file, one per line" — found by running
// `giraffe find exclude` before writing LoadRoots and
// factored out, rather than writing LoadRoots as a second
// near-identical reader beside what was then LoadExclude. LoadExclude
// itself (above) no longer uses this: gitignore syntax defines its own
// blank/comment/trim rules, applied by ParsePattern, and pre-processing
// its lines here would only diverge from them.
func readLines(root, name string) (lines []string, lineNos []int, err error) {
	return readLinesAt(filepath.Join(root, Dir, name))
}

func readLinesAt(path string) (lines []string, lineNos []int, err error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", path, err)
	}
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
		lineNos = append(lineNos, i+1)
	}
	return lines, lineNos, nil
}

// LoadExclude reads the per-project scope configuration in
// .giraffe/exclude: exclusion patterns, in gitignore syntax — the same
// syntax and the same parser (scanner.ParsePattern) .gitignore itself
// uses ("there is one parser to write, not two").
// A missing file means no project-level exclusions beyond the scanner's
// own defaults. A line ParsePattern cannot make sense of is skipped
// silently, exactly as an unrecognised .gitignore line is — the same
// forward-compatibility guard, not a licence to leave anything gitignore
// specifies today unimplemented (see ParsePattern's own doc comment).
//
// Read as raw lines, not through readLines: readLines' own trimming and
// blank/comment stripping is right for LoadRoots (a plain path list),
// but gitignore syntax defines its own blank-line, comment, and
// trailing-whitespace rules (ParsePattern), and this file must apply
// them exactly the way .gitignore does — pre-trimming here would only
// diverge from that, not simplify it.
//
// Operator language assignments ("ext:<x>", "ext:<x> lang:<y>") no
// longer live here ("extension definitions are
// not exclusion rules") — see LoadExtensions, extensions.go. Previously
// they were distinguished from exclusion patterns by line
// shape, which is exactly why exclude could not simply be gitignore
// syntax; moving them out removes that conflict entirely, and with it
// the hard-error path for exclude specifically (an assignment
// mistyped in exclude is now just an ordinary, unparseable-or-not
// gitignore line — LoadExtensions keeps its own hard error for its own
// file, where the fixed assignment grammar is everything the file has).
//
// Hand-written, unlike everything under cacheDir: authored by the
// operator, and theirs to commit or not — portable and committable.
func LoadExclude(root string) (patterns []scanner.Pattern, err error) {
	data, err := os.ReadFile(filepath.Join(root, Dir, "exclude"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s/exclude: %w", Dir, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		p, ok := scanner.ParsePattern(line)
		if !ok {
			continue
		}
		patterns = append(patterns, p)
	}
	return patterns, nil
}

// LoadRoots reads .giraffe/roots: paths to other project roots to
// include in this invocation's search. A missing file means this
// invocation searches only its own root.
//
// This is the mechanism proposed, and confirmed by
// the operator: a local, uncommitted list — which sibling checkouts
// exist is a fact about this machine, not this project, so it stays out
// of the cache directory (it is hand-written, not derived) but is still
// expected to remain uncommitted in the ordinary case.
func LoadRoots(root string) ([]string, error) {
	lines, _, err := readLines(root, "roots")
	return lines, err
}
