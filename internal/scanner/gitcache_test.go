package scanner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// askCounter has git trace its calls into a file, and returns how many
// times it has been asked what it ignores since the last look.
func askCounter(t *testing.T) func() int {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	seen := 0
	return func() int {
		t.Helper()
		data, err := os.ReadFile(trace)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		n := strings.Count(string(data), "ls-files -z --others --ignored")
		n, seen = n-seen, n
		return n
	}
}

func TestWalk_AsksGitOnlyWhenTheAnswerCanHaveChanged(t *testing.T) {
	home := gitSandbox(t)
	asked := askCounter(t)
	excludes := filepath.Join(home, "excludes")
	included := filepath.Join(home, "included")
	appendFile(t, excludes, "globally/\n")
	appendFile(t, included, "[core]\n\texcludesFile = "+excludes+"\n")
	appendFile(t, filepath.Join(home, ".gitconfig"), "[include]\n\tpath = "+included+"\n")

	root := excludedRepo(t)
	writeFile(t, root, "globally/g.go", "package g\n")

	// walk, once what was just written is older than the racy window.
	var cache WalkCache
	walk := func() []string {
		t.Helper()
		time.Sleep(2 * racyWindow)
		var kept []string
		kept, cache = untrackedKept(t, root, Scope{}, cache)
		return kept
	}
	walk()
	if n := asked(); n != 1 {
		t.Fatalf("the first walk asked %d times", n)
	}

	for _, step := range []struct {
		name   string
		change func()
		asks   int
	}{
		{"nothing", func() {}, 0},
		{"a file saved over itself", func() {
			writeFile(t, root, "pkg/a/new.tmp", "package a\n\n// saved\n")
			if err := os.Rename(filepath.Join(root, "pkg/a/new.tmp"), filepath.Join(root, "pkg/a/new.go")); err != nil {
				t.Fatal(err)
			}
		}, 0},
		{"a file edited in place", func() { appendFile(t, filepath.Join(root, "pkg/a/new.go"), "// more\n") }, 0},
		{"a change inside a directory ignored by name", func() { writeFile(t, root, "build/more.go", "package out\n") }, 0},
		{"a new file git keeps", func() { writeFile(t, root, "pkg/a/other.go", "package a\n") }, 1},
		{"a new file git ignores", func() { writeFile(t, root, "pkg/a/other.log", "x\n") }, 1},
		{"a new file git keeps, where all else is ignored", func() { writeFile(t, root, "onlyignored/kept.go", "package k\n") }, 1},
		{"a new directory", func() { writeFile(t, root, "fresh/deep/run.log", "x\n") }, 1},
		{"info/exclude", func() { appendFile(t, filepath.Join(root, ".git", "info", "exclude"), "work/\n") }, 1},
		{"the global excludes file", func() { appendFile(t, excludes, "fresh/\n") }, 1},
		{"an included config file", func() {
			appendFile(t, filepath.Join(home, "other"), "pkg/a/new.go\n")
			appendFile(t, included, "[core]\n\texcludesFile = "+filepath.Join(home, "other")+"\n")
		}, 1},
		{"a .gitignore edited in place", func() { appendFile(t, filepath.Join(root, ".gitignore"), "other.go\n") }, 1},
		{"the git index", func() { gitRun(t, root, "add", "onlyignored/kept.go") }, 1},
		{"a directory becoming a repository", func() {
			writeFile(t, root, "fresh2/x.go", "package x\n")
			walk()
			asked()
			gitRun(t, filepath.Join(root, "fresh2"), "init", "-q")
		}, 0}, // it is another repository now, and is not entered
	} {
		step.change()
		kept := walk()
		if n := asked(); n != step.asks {
			t.Errorf("%s: git was asked %d times, want %d", step.name, n, step.asks)
		}
		want := gitList(t, root, "--others", "--exclude-standard")
		// git names a nested repository; the walk leaves it out.
		want = slices.DeleteFunc(want, func(p string) bool { return p == "fresh2/" })
		if !slices.Equal(kept, want) {
			t.Errorf("%s: walk kept %q, git keeps %q", step.name, kept, want)
		}
		if walk(); asked() != 0 {
			t.Errorf("%s: git was asked again with nothing changed since", step.name)
		}
	}
}

// An answer given while the tree was being written to is not kept.
func TestWalk_DoesNotKeepAnAnswerThatMayBeBehind(t *testing.T) {
	gitSandbox(t)
	root := t.TempDir()
	gitRun(t, root, "init", "-q")
	writeFile(t, root, "a.go", "package a\n")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(root, later, later); err != nil {
		t.Fatal(err)
	}
	_, _, _, next, err := Walk(context.Background(), root, WalkCache{})
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Repos) != 0 || next.Asked {
		t.Errorf("kept an answer for a tree written since git was asked: %v", next.Repos)
	}
}

func TestWalk_AsksWhatIsDeclaredOnlyWhenGitmodulesHasChanged(t *testing.T) {
	gitSandbox(t)
	root := submoduleRepo(t)
	writeFile(t, root, "extra/e.go", "package e\n")
	gitRun(t, filepath.Join(root, "extra"), "init", "-q")

	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	calls := func(of string) int {
		data, err := os.ReadFile(trace)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return strings.Count(string(data), of)
	}
	var cache WalkCache
	walk := func() (files []string) {
		t.Helper()
		time.Sleep(2 * racyWindow)
		var err error
		if files, _, _, cache, err = Walk(context.Background(), root, cache); err != nil {
			t.Fatal(err)
		}
		return files
	}
	const git, declared = "built-in: git ", "config -z --file .gitmodules"

	walk()
	before := calls(git)
	if walk(); calls(git) != before {
		t.Errorf("an unchanged tree asked git %d times", calls(git)-before)
	}

	before = calls(declared)
	appendFile(t, filepath.Join(root, ".gitmodules"), "[submodule \"extra\"]\n\tpath = extra\n\turl = ./extra\n")
	if files := walk(); !slices.Contains(files, "extra/e.go") || calls(declared)-before != 1 {
		t.Errorf("declared: asked %d times and walked %q", calls(declared)-before, files)
	}

	before = calls(declared)
	if err := os.Remove(filepath.Join(root, ".gitmodules")); err != nil {
		t.Fatal(err)
	}
	if files := walk(); slices.Contains(files, "extra/e.go") || slices.Contains(files, "sub/inner.go") || calls(declared) != before {
		t.Errorf("no .gitmodules: asked %d times and walked %q", calls(declared)-before, files)
	}
}
