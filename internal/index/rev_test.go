package index

import (
	"context"
	"testing"

	"github.com/sopranoworks/giraffe/internal/lang"
	"github.com/sopranoworks/giraffe/internal/scanner"
)

// A revision's tree is read from the repository's
// objects, whatever the work tree holds now.
func TestExtractRev(t *testing.T) {
	root := gitRepo(t)
	writeFile(t, root, "a.go", "package a\n\n// F is old.\nfunc F() {}\n")
	gitCommit(t, root, "a.go")
	writeFile(t, root, "a.go", "package a\n\nfunc G() { F() }\n")
	writeFile(t, root, "examples/x.go", "package x\n")
	gitCommit(t, root, "a.go", "examples/x.go")
	writeFile(t, root, "a.go", "package a\n\nfunc H() {}\n") // not committed

	scope := scanner.Scope{Markers: lang.RegisteredMarkers()}
	old, err := ExtractRev(context.Background(), root, "HEAD~1", scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	cur, err := ExtractRev(context.Background(), root, "HEAD", scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := func(f Facts) (s string) {
		for _, e := range f.Entries {
			s += e.Kind + ":" + e.Name + " "
		}
		return s
	}
	if got := names(old); got != "file:a func:F " {
		t.Errorf("HEAD~1: %s", got)
	}
	if got := names(cur); got != "file:a func:G " {
		t.Errorf("HEAD (examples/ excluded by default, the work tree's H not seen): %s", got)
	}
	if len(cur.Calls) != 1 || cur.Calls[0].Name != "F" || cur.Entries[0].Size != 28 || cur.Entries[0].DeclCount != 1 {
		t.Errorf("calls %+v, file entry %+v", cur.Calls, cur.Entries[0])
	}
}
