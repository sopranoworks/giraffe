package index

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"iter"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/sopranoworks/giraffe/internal/crash"
	"github.com/sopranoworks/giraffe/internal/entry"
	"github.com/sopranoworks/giraffe/internal/lang"
	"github.com/sopranoworks/giraffe/internal/scanner"
)

// Facts is what giraffe knows about one tree: every entry and every
// call site, the file entries' Size and DeclCount filled in, as the
// index holds them.
type Facts struct {
	Entries []entry.Entry
	Calls   []entry.Call
	// Warnings are the files a language module claimed and could not
	// read, path first, as ## warnings prints them.
	Warnings []string
}

// ExtractRev reads the tree of the git revision rev of the repository
// at root from the repository's objects — nothing is checked out — and
// runs every file through the same chain the index does: the files scope keeps, each in its project, each handed to
// lang.Extract. rev is anything git rev-parse takes.
func ExtractRev(ctx context.Context, root, rev string, scope scanner.Scope, assignments map[string]string) (Facts, error) {
	var metas []scanner.FileMeta
	var markerPaths []string
	if err := scanner.StreamTree(ctx, root, rev, scope,
		func(m scanner.FileMeta) { metas = append(metas, m) },
		func(p string) { markerPaths = append(markerPaths, p) }); err != nil {
		return Facts{}, err
	}
	fallback := filepath.Base(root)
	markerDirs := scanner.MarkerDirs(markerPaths)
	markersByDir := buildMarkersByDir(markerPaths)
	names := scanner.ProjectNames(markerDirs, fallback)

	type result struct {
		entries []entry.Entry
		calls   []entry.Call
		warn    error
	}
	results := make([]result, len(metas))
	work := make(chan int, 2*extractWorkers)
	contents := make([][]byte, len(metas))
	var wg sync.WaitGroup
	for range extractWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer crash.Handle()
			for i := range work {
				m := metas[i]
				f := scanner.WithContent(m.Path, contents[i])
				project := scanner.ProjectFor(m.Path, markerDirs, names, fallback)
				es, cs, declined := lang.Extract(f, project, assignments, markersByDir[scanner.OwningDir(m.Path, markerDirs)])
				patchFileEntry(es, m.Size)
				results[i] = result{es, cs, declined}
				contents[i] = nil
			}
		}()
	}
	err := readBlobs(ctx, root, metas, func(i int, b []byte) {
		contents[i] = b
		work <- i
	})
	close(work)
	wg.Wait()
	if err != nil {
		return Facts{}, err
	}
	var out Facts
	for i, r := range results {
		out.Entries = append(out.Entries, r.entries...)
		out.Calls = append(out.Calls, r.calls...)
		if r.warn != nil {
			out.Warnings = append(out.Warnings, metas[i].Path+": "+r.warn.Error())
		}
	}
	return out, nil
}

// readBlobs reads every meta's blob, in order, through one
// `git cat-file --batch`, handing each to got with its index.
func readBlobs(ctx context.Context, root string, metas []scanner.FileMeta, got func(i int, content []byte)) error {
	cmd := exec.CommandContext(ctx, "git", "cat-file", "--batch")
	cmd.Dir = root
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("git cat-file: %w", err)
	}
	go func() {
		defer in.Close()
		w := bufio.NewWriter(in)
		for _, m := range metas {
			if _, err := w.WriteString(m.BlobHash + "\n"); err != nil {
				return
			}
		}
		_ = w.Flush()
	}()
	r := bufio.NewReaderSize(outPipe, 1<<20)
	var readErr error
	for i := range metas {
		header, err := r.ReadString('\n')
		if err != nil {
			readErr = fmt.Errorf("git cat-file: %w", err)
			break
		}
		f := strings.Fields(header)
		if len(f) != 3 || f[1] != "blob" {
			readErr = fmt.Errorf("git cat-file: unexpected %q for %s", strings.TrimSpace(header), metas[i].Path)
			break
		}
		n, _ := strconv.Atoi(f[2])
		b := make([]byte, n+1) // the content and its trailing newline
		if _, err := io.ReadFull(r, b); err != nil {
			readErr = fmt.Errorf("git cat-file: %w", err)
			break
		}
		got(i, b[:n])
	}
	if readErr != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return readErr
	}
	return cmd.Wait()
}

// AllCalls is every call site in the store, file by file in path
// order, each file's in the order the store keeps them.
func (s *Store) AllCalls() iter.Seq[entry.Call] {
	return func(yield func(entry.Call) bool) {
		for _, p := range s.filePaths() {
			for _, c := range s.callsOf(p) {
				if !yield(c) {
					return
				}
			}
		}
	}
}
