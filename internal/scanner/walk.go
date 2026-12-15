package scanner

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// HasGitDir reports whether root has its own .git entry — a directory
// for an ordinary checkout, a file for a linked worktree or submodule
// (both make git commands meaningful here). A root with neither has no
// git repository of its own: enumeration falls
// back to Walk for everything, rather than asking git a question it can
// only answer with "fatal: not a git repository". Checked structurally,
// once, rather than by running git and classifying its failure —
// cheaper (no subprocess at all) and does not depend on parsing git's
// own error text. Does not walk upward looking for an ancestor .git the
// way git's own repository discovery does: a giraffe scan root is
// always given explicitly, never inferred.
func HasGitDir(root string) bool {
	_, err := os.Lstat(filepath.Join(root, ".git"))
	return err == nil
}

// WalkCache is Walk's own incremental state, opaque to every caller but
// this package — persisted across invocations by index.Refresh
// (no resident process, so a directory's mtime is only useful to the
// next call if it is written down). The zero value is a valid "nothing
// known yet" cache: Walk treats every directory as
// unseen and reads it fresh.
type WalkCache struct {
	Dirs map[string]WalkDirEntry // key: root-relative directory path, "." for root itself
	// Repos is git's answer for each repository root walked, by the
	// same key.
	Repos map[string]GitAnswer
	// Modules is what each of them declares as submodules, by the same
	// key.
	Modules map[string]Declared
	// Asked is true when this call asked git and kept what it said, so
	// that the cache is worth writing down. It is not persisted.
	Asked bool
}

// WalkDirEntry is one directory's own state as of the call that found
// it: its mtime, and the file and subdirectory basenames it held —
// every subdirectory found, regardless of whether Walk went on to
// prune it (pruning is re-decided every call, from
// current exclusion rules, not baked into what gets cached — see
// walkDir's own comment on why). Read again, unread, on a later call
// whose fresh stat of the same directory still matches ModTime — see
// Walk's own doc comment for why that is a sound thing to trust rather
// than merely a fast one.
type WalkDirEntry struct {
	ModTime int64
	Files   []string
	Subdirs []string
	// Gitignore is the state of the directory's .gitignore, in a
	// repository: a change made in place moves no directory's mtime.
	Gitignore string
}

// Walk resolves every regular file (and symlink — never followed, so a
// symlink to a directory cannot create a cycle) under root by reading
// the directory tree directly, rather than asking git. It is the
// mechanism for a root with no .git of its own, reused for
// the untracked half of an ordinary git repository via the same
// recursion: "one walker, two callers".
//
// prev is the previous call's own returned WalkCache — the zero value
// on a first call, or whenever no prior cache is available. next is
// what the caller should persist for the call after this one.
// gitignore is what the walk learned about ignored paths — for a
// repository, what git itself ignores there (gitIgnored); elsewhere,
// the rules of each .gitignore found, scoped to the directory that
// declared it — which a caller's own post-hoc filtering pass
// (FilterWalked) needs to reproduce the same exclusion decisions Walk
// itself used to prune, over files Walk did not prune outright. git's
// answer is kept in the cache and used again while what it rests on
// is unchanged (GitAnswer).
//
// A directory whose fresh stat mtime still matches prev's own record
// for it is not re-read (os.ReadDir) — its cached file and subdirectory
// names are reused directly — but is still visited and stat'd, and
// every one of its subdirectories is still walked the same way:
// recursion does not stop at an unchanged parent, because a change
// three levels down only moves that directory's own mtime, never an
// ancestor's. This is what makes the
// cache sound rather than merely fast: it is keyed on exactly the fact
// that changes when a directory's own entries do (POSIX updates a
// directory's mtime on any add, remove, or rename within it), not on a
// proxy that can lag behind that the way .git/index can lag the working
// tree — a directory the cache confirms unchanged genuinely
// still holds the files and subdirectories it held last call, so
// nothing here needs to re-verify a cache hit against disk the way
// index/enum.go's existingMarkers must for the tracked half's own
// HEAD-adjacent cache.
//
// What this misses:
//   - mtime granularity: two changes inside one directory closer
//     together than the filesystem clock can distinguish look like one
//     write. Nothing is lost — every file either change touched is
//     still among the directory's freshly read children — only the
//     distinction between them.
//   - a file modified in place, which never moves its own directory's
//     mtime at all. Not this cache's job: classify's own per-file stat
//     comparison runs over every path this
//     function returns exactly as it would over any other, and catches
//     it there. The same is true of a .gitignore file modified in
//     place — see loadGitignore's own comment for why that is read
//     fresh regardless of this cache, rather than inheriting this same
//     blind spot.
//   - a filesystem that does not update a directory's mtime on
//     add/remove/rename inside it at all (some FAT variants, some
//     network mounts). Degrades silently to a full read of that subtree
//     on every call — slower, never wrong: nothing here trusts a cache
//     entry for a directory whose own mtime it cannot compare.
//
// ctx bounds this the same way it bounds a git subprocess elsewhere in
// this package — checked once per directory visited, so a
// pathological tree is interrupted rather than run to completion
// regardless of the caller's own timeout.
//
// A directory in a repository with its own .git is entered only where
// it is a submodule, declared in the .gitmodules of the repository
// holding it (DeclaredSubmodules). Under a root that is no repository,
// each repository found in it is entered, and the same holds below
// each.
//
// boundaries is every submodule root found along the way — any
// declared one, at any depth, with its own .git (HasGitDir),
// root itself excluded (a submodule is a separate
// repository, and root is never "inside" itself). A caller's own
// filtering pass (FilterWalked) needs it for the same reason it needs
// gitignore: a rule discovered above a boundary must not be applied to
// a path below it.
func Walk(ctx context.Context, root string, prev WalkCache) (files []string, gitignore []GitignoreRule, boundaries []string, next WalkCache, err error) {
	w := &walker{ctx: ctx, absRoot: root, prev: prev, askedAt: make(map[string]time.Time)}
	for {
		stale, err := w.pass()
		if err != nil {
			return nil, nil, nil, WalkCache{}, err
		}
		if len(stale) == 0 {
			break
		}
		// Something a kept answer rests on has changed. What it pruned
		// may be wrong, so the tree is gone over again, over the
		// listings just read, with git asked about those repositories.
		w.prev, w.stale = w.next, stale
	}
	w.dropRacy()
	w.next.Asked = w.next.Asked || w.asked
	sort.Strings(w.files) // deterministic regardless of directory read order
	return w.files, w.gitignore, w.boundaries, w.next, nil
}

// racyWindow covers the lag of a file system's clock behind the
// process's: a change stamped this long before git was asked may have
// come after.
const racyWindow = 20 * time.Millisecond

// walker is one Walk call's state.
type walker struct {
	ctx        context.Context
	absRoot    string
	prev       WalkCache
	stale      map[string]bool      // repositories whose kept answer is not to be used
	askedAt    map[string]time.Time // repositories asked, in any pass, and when
	next       WalkCache
	files      []string
	gitignore  []GitignoreRule
	boundaries []string
	declared   map[string]bool // the submodules declared by the repositories walked
	asked      bool            // git was asked about a .gitmodules, in any pass

	kept    map[string]bool      // repositories answered from prev in this pass
	changed map[string]bool      // those of them whose tree differs from prev's
	nested  map[string][]string  // the repositories found nested in each
	newest  map[string]time.Time // the latest mtime seen in each one's tree
}

// pass walks the tree once, and returns the repositories it answered
// from the cache whose answer no longer holds.
func (w *walker) pass() (stale map[string]bool, err error) {
	w.next = WalkCache{Dirs: make(map[string]WalkDirEntry), Repos: make(map[string]GitAnswer), Modules: make(map[string]Declared)}
	w.files, w.gitignore, w.boundaries = nil, nil, nil
	w.declared = make(map[string]bool)
	w.kept, w.changed = make(map[string]bool), make(map[string]bool)
	w.nested, w.newest = make(map[string][]string), make(map[string]time.Time)
	if err := w.walkDir(".", "", defaultExcludeRules()); err != nil {
		return nil, err
	}
	stale = make(map[string]bool)
	for repo, answer := range w.next.Repos {
		nested := w.nested[repo]
		slices.Sort(nested)
		if w.kept[repo] {
			if w.changed[repo] || !slices.Equal(nested, answer.Nested) {
				stale[repo] = true
			}
			continue
		}
		answer.Nested = nested
		w.next.Repos[repo] = answer
	}
	return stale, nil
}

// dropRacy forgets an answer given while its repository was still being
// written to: the cache would hold the new names beside an answer that
// may not have seen them, and nothing would ever ask again. It is not
// kept, so the next call asks.
func (w *walker) dropRacy() {
	for repo, at := range w.askedAt {
		answer, ok := w.next.Repos[repo]
		if !ok {
			continue
		}
		newest := w.newest[repo]
		for _, p := range answer.Watched {
			if info, err := os.Stat(p); err == nil && info.ModTime().After(newest) {
				newest = info.ModTime()
			}
		}
		if newest.After(at.Add(-racyWindow)) {
			delete(w.next.Repos, repo)
			continue
		}
		w.next.Asked = true
	}
}

// answerFor is git's answer for the repository rooted at relDir: the
// kept one while its sources are as they were, else a new one.
func (w *walker) answerFor(relDir, absDir string) (GitAnswer, error) {
	if a, ok := w.prev.Repos[relDir]; ok && !w.stale[relDir] && a.Stamp == stampOf(a.Watched) {
		if _, asked := w.askedAt[relDir]; !asked {
			w.kept[relDir] = true
		}
		return a, nil
	}
	at := time.Now()
	a, err := askGit(w.ctx, absDir)
	if err == nil {
		w.askedAt[relDir] = at
	}
	return a, err
}

// walkDir visits relDir, then recurses into whichever of its own
// subdirectories rules — ancestorRules plus relDir's own, see below —
// do not exclude. A repository's root adds what git ignores in it, and
// from there down (repo, that root) no .gitignore is read here: git has
// already applied them. Outside a repository, or in one git cannot
// read, repo is "" and relDir's .gitignore adds its rules.
//
// rules is never baked into what gets cached: WalkDirEntry.Subdirs
// always holds every subdirectory a fresh os.ReadDir found (bar
// .git), and the decision to prune a given child is re-made from the
// current rules on every call, in the loop below, whether that child
// list came from a fresh read or from prev's own cache. This is
// deliberate, not an oversight — a directory's own mtime does not move
// when an exclude rule's *content* changes in place (the same miss
// loadGitignore's own comment names), so baking a prune decision into
// the cached listing the way defaultExclude-only pruning safely could
// would let a stale decision survive a rule change indefinitely
// whenever the surrounding directory itself happened not to change.
func (w *walker) walkDir(relDir, repo string, ancestorRules []GitignoreRule) error {
	if err := w.ctx.Err(); err != nil {
		return err
	}

	absDir := filepath.Join(w.absRoot, relDir)
	info, err := os.Stat(absDir)
	if err != nil {
		if os.IsNotExist(err) && relDir != "." {
			// Vanished between the parent's read and this visit (e.g. a
			// race with an editor's save-as-rename) — the same race
			// statSize already tolerates for a file, here for a
			// directory: left out of the result, not fatal.
			return nil
		}
		return err
	}
	mtime := info.ModTime().UnixNano()

	// relDir's own .git makes it a repository root. A declared
	// submodule is recorded before rules are computed below, so
	// included's own crossesBoundary check (scanner.go) can see it for
	// every path this call and its recursive children go on to find,
	// not only ones found after some later directory.
	// root itself (relDir == ".") is never a boundary of itself, even
	// when it has its own .git (the ordinary hasGit case) — there is
	// nothing "outside" root within this one Walk call.
	isRepo := HasGitDir(absDir)
	if relDir != "." && isRepo {
		if !w.declared[relDir] && w.insideRepository(relDir) {
			return nil // another repository
		}
		w.boundaries = append(w.boundaries, relDir)
		if repo != "" {
			w.nested[repo] = append(w.nested[repo], relDir)
		}
	}

	if relDir == "." || isRepo {
		declared, err := w.declaredIn(relDir, absDir)
		if err != nil {
			return err
		}
		for _, d := range declared {
			w.declared[d] = true
		}
	}

	var ownRules []GitignoreRule
	if isRepo {
		answer, err := w.answerFor(relDir, absDir)
		if ctxErr := w.ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		repo = ""
		if err == nil {
			repo = relDir
			w.next.Repos[relDir] = answer
			ignored := make(map[string]bool, len(answer.Ignored))
			for _, p := range answer.Ignored {
				ignored[p] = true
			}
			ownRules = []GitignoreRule{{dir: relDir, ignored: ignored, fromGitignore: true}}
		}
	}
	if repo == "" {
		ownRules = loadGitignore(w.absRoot, relDir)
	}
	w.gitignore = append(w.gitignore, ownRules...)
	rules := ancestorRules
	if len(ownRules) > 0 {
		rules = make([]GitignoreRule, 0, len(ancestorRules)+len(ownRules))
		rules = append(rules, ancestorRules...)
		rules = append(rules, ownRules...)
	}

	old, had := w.prev.Dirs[relDir]
	var fileNames, subdirNames []string
	if had && old.ModTime == mtime {
		fileNames, subdirNames = old.Files, old.Subdirs
	} else {
		entries, err := os.ReadDir(absDir)
		if err != nil {
			return err
		}
		for _, de := range entries {
			name := de.Name()
			if name == ".git" {
				// An ordinary repository's own metadata directory, or
				// — the same name, but a regular file — a linked
				// worktree's or a submodule's own gitdir pointer
				// (confirmed against a real
				// submodule fixture: `sub/.git` is a 28-byte text file
				// containing "gitdir: ..."). Neither is ever content
				// to index, at any depth, regardless of type.
				continue
			}
			switch {
			case de.IsDir():
				subdirNames = append(subdirNames, name)
			case de.Type().IsRegular(), de.Type()&os.ModeSymlink != 0:
				fileNames = append(fileNames, name)
			}
		}
	}
	entry := WalkDirEntry{ModTime: mtime, Files: fileNames, Subdirs: subdirNames}
	if repo != "" {
		w.saw(repo, info.ModTime())
		if slices.Contains(fileNames, ".gitignore") {
			file := filepath.Join(absDir, ".gitignore")
			entry.Gitignore = fileStamp(file)
			if gi, err := os.Stat(file); err == nil {
				w.saw(repo, gi.ModTime())
			}
		}
		// Names, not mtimes: a file saved by renaming a new one over it
		// moves its directory's mtime and changes nothing git says.
		if w.kept[repo] && (!had || old.Gitignore != entry.Gitignore ||
			!slices.Equal(old.Files, fileNames) || !slices.Equal(old.Subdirs, subdirNames)) {
			w.changed[repo] = true
		}
	}
	w.next.Dirs[relDir] = entry

	for _, f := range fileNames {
		w.files = append(w.files, path.Join(relDir, f))
	}
	for _, d := range subdirNames {
		childRel := path.Join(relDir, d)
		if prunes(childRel, rules, w.boundaries) {
			continue
		}
		if err := w.walkDir(childRel, repo, rules); err != nil {
			return err
		}
	}
	return nil
}

// insideRepository reports whether relDir lies in the tree of a
// repository: the root's, or one found in a root that is not one.
func (w *walker) insideRepository(relDir string) bool {
	return HasGitDir(w.absRoot) || slices.ContainsFunc(w.boundaries, func(b string) bool {
		return strings.HasPrefix(relDir, b+"/")
	})
}

// saw records an mtime met in repo's tree.
func (w *walker) saw(repo string, mtime time.Time) {
	if mtime.After(w.newest[repo]) {
		w.newest[repo] = mtime
	}
}

// prunes reports whether childRel should be skipped entirely — never
// stat'd, never gaining a WalkCache entry, never contributing a file to
// the result — using only rules safe to prune by: defaultExclude and
// whatever git ignores, or .gitignore rules say, on the way down to
// this point (rules, built up in walkDir). Never scope.Exclude
// (.giraffe/exclude) — that stays a post-hoc filter only, applied in
// FilterWalked: a negated pattern there can reach back into an
// otherwise-excluded directory to re-include one specific path, and
// pruning during the walk itself would
// make that path permanently unreachable regardless — a silent "does
// not exist", ruled out everywhere.
//
// .gitignore's own negation has no equivalent need here — verified
// against real git with `git check-ignore -v` against a fixture
// containing "build/\n!build/keep.txt": the negated file stays
// ignored, because real git itself cannot re-include a path whose
// parent directory is excluded. Pruning by a .gitignore-sourced rule
// therefore never diverges from what git itself would already do;
// only .giraffe/exclude's own, more permissive negation needs the
// deferred, post-hoc treatment.
//
// boundaries is every submodule root found so far, on the way down to
// childRel — sufficient for included's own crossesBoundary check
// (scanner.go), which only ever needs to know about a boundary at or
// above the path being decided, never one still undiscovered below it.
func prunes(childRel string, rules []GitignoreRule, boundaries []string) bool {
	return !included(childRel, rules, true, boundaries)
}
