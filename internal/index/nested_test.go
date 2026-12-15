package index

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sopranoworks/giraffe/internal/scanner"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	args = append([]string{"-c", "protocol.file.allow=always", "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

// Of the repositories below the root only declared submodules, at any
// depth, are part of it: linked worktrees, one of them added to the
// index, and an unrelated repository are not.
func TestRefresh_IndexesNoRepositoryButDeclaredSubmodules(t *testing.T) {
	inner := gitRepo(t)
	writeFile(t, inner, "inner.go", "package p\n\nfunc Inner() {}\n")
	gitCommit(t, inner, "inner.go")
	library := gitRepo(t)
	writeFile(t, library, "lib.go", "package p\n\nfunc Library() {}\n")
	gitCommit(t, library, "lib.go")
	git(t, library, "submodule", "add", "-q", inner, "inner")
	git(t, library, "commit", "-q", "-m", "c")

	root := gitRepo(t)
	writeFile(t, root, "main.go", "package p\n\nfunc Main() {}\n")
	gitCommit(t, root, "main.go")
	git(t, root, "submodule", "add", "-q", library, "sub")
	git(t, root, "submodule", "update", "-q", "--init", "--recursive")
	git(t, root, "commit", "-q", "-m", "c")
	git(t, root, "worktree", "add", "-q", "--detach", "worktrees/one")
	git(t, root, "worktree", "add", "-q", "--detach", "deeper/worktrees/two")
	git(t, root, "worktree", "add", "-q", "--detach", "added")
	git(t, root, "add", "added")
	writeFile(t, root, "other/other.go", "package p\n\nfunc Other() {}\n")
	git(t, filepath.Join(root, "other"), "init", "-q")
	writeFile(t, root, "untracked.go", "package p\n\nfunc Untracked() {}\n")

	// The walk's own files: what git lists as untracked, without the
	// repositories it names as directories, and the submodules' files.
	want := []string{"sub/.gitmodules", "sub/inner/inner.go", "sub/lib.go"}
	for _, p := range strings.Split(git(t, root, "ls-files", "-z", "--others", "--exclude-standard"), "\x00") {
		if p != "" && !strings.HasSuffix(p, "/") {
			want = append(want, p)
		}
	}
	slices.Sort(want)
	walked, _, _, _, err := scanner.Walk(context.Background(), root, scanner.WalkCache{})
	if err != nil {
		t.Fatal(err)
	}
	tracked := strings.Split(git(t, root, "ls-files", "-z"), "\x00")
	walked = slices.DeleteFunc(walked, func(p string) bool { return slices.Contains(tracked, p) })
	if !slices.Equal(walked, want) {
		t.Errorf("walked %q, want %q", walked, want)
	}

	// The second pass has the first one's caches to go on.
	for range 2 {
		s := mustRefresh(t, root)
		var got []string
		for e := range s.All() {
			if e.Kind == "func" {
				got = append(got, e.Path)
			}
		}
		closeStore(t, s)
		slices.Sort(got)
		if want := []string{"main.go", "sub/inner/inner.go", "sub/lib.go", "untracked.go"}; !slices.Equal(got, want) {
			t.Errorf("functions indexed at %q, want %q", got, want)
		}
	}
}

// A root that is no repository holds repositories of its own, each of
// them indexed; inside each the rule is the same.
func TestRefresh_IndexesEveryRepositoryOfAFolder(t *testing.T) {
	root := t.TempDir()
	for name, fn := range map[string]string{"first": "First", "second": "Second"} {
		dir := filepath.Join(root, name)
		writeFile(t, dir, name+".go", "package p\n\nfunc "+fn+"() {}\n")
		git(t, dir, "init", "-q")
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", "c")
	}
	git(t, filepath.Join(root, "first"), "worktree", "add", "-q", "--detach", "worktrees/one")

	for range 2 {
		s := mustRefresh(t, root)
		var got []string
		for e := range s.All() {
			if e.Kind == "func" {
				got = append(got, e.Path)
			}
		}
		closeStore(t, s)
		slices.Sort(got)
		if want := []string{"first/first.go", "second/second.go"}; !slices.Equal(got, want) {
			t.Errorf("functions indexed at %q, want %q", got, want)
		}
	}
}
