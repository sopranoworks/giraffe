package scanner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// gitSandbox points git at an empty home, so that only the exclude
// sources a test writes are in force, and returns that home.
func gitSandbox(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return home
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

func gitList(t *testing.T, dir string, args ...string) []string {
	t.Helper()
	out := gitRun(t, dir, append([]string{"ls-files", "-z"}, args...)...)
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths
}

// untrackedKept is what enumeration takes from the walk: every walked
// path that is not tracked and survives the rules.
func untrackedKept(t *testing.T, root string, scope Scope, prev WalkCache) ([]string, WalkCache) {
	t.Helper()
	paths, ignore, boundaries, next, err := Walk(context.Background(), root, prev)
	if err != nil {
		t.Fatal(err)
	}
	tracked := map[string]bool{}
	for _, p := range gitList(t, root) {
		tracked[p] = true
	}
	var kept []string
	FilterWalked(root, paths, tracked, scope, ignore, boundaries, func(m FileMeta) { kept = append(kept, m.Path) }, func(string) {})
	sort.Strings(kept)
	return kept, next
}

func notOpened(t *testing.T, cache WalkCache, dirs ...string) {
	t.Helper()
	for opened := range cache.Dirs {
		for _, d := range dirs {
			if opened == d || strings.HasPrefix(opened, d+"/") {
				t.Errorf("the walk opened %s, inside the ignored %s", opened, d)
			}
		}
	}
}

func appendFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// excludedRepo is a repository with something ignored through each
// source git reads: a tracked tree, copies of it under a directory only
// .git/info/exclude lists, another under a directory only the global
// excludes file lists, .gitignore files, and untracked work.
func excludedRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gitRun(t, root, "init", "-q")
	writeFile(t, root, "go.mod", "module example.invalid/x\n")
	writeFile(t, root, "pkg/a/a.go", "package a\n")
	writeFile(t, root, "pkg/b/b.go", "package b\n")
	gitRun(t, root, "add", "go.mod", "pkg")

	writeFile(t, root, ".worktrees/one/pkg/a/a.go", "package a\n")
	writeFile(t, root, ".worktrees/two/pkg/b/b.go", "package b\n")
	writeFile(t, root, "outputs/pkg/a/a.go", "package a\n")
	appendFile(t, filepath.Join(root, ".git", "info", "exclude"), ".worktrees/\n/pkg/a/local.go\n")

	writeFile(t, root, ".gitignore", "build/\ngen/*\n!gen/keep\n*.log\n!pkg/b/kept.log\n")
	writeFile(t, root, "build/out.go", "package out\n")
	writeFile(t, root, "gen/drop/d.go", "package drop\n")
	writeFile(t, root, "gen/keep/k.go", "package keep\n")
	writeFile(t, root, "pkg/a/local.go", "package a\n")
	writeFile(t, root, "pkg/a/new.go", "package a\n")
	writeFile(t, root, "pkg/a/run.log", "x\n")
	writeFile(t, root, "pkg/b/kept.log", "x\n")
	writeFile(t, root, "onlyignored/run.log", "x\n")
	writeFile(t, root, "work/notes.md", "x\n")
	return root
}

func TestWalk_IgnoresWhatGitIgnores(t *testing.T) {
	for name, global := range map[string]func(t *testing.T, home string){
		"core.excludesFile": func(t *testing.T, home string) {
			excludes := filepath.Join(home, "excludes")
			appendFile(t, excludes, "outputs/\n")
			appendFile(t, filepath.Join(home, ".gitconfig"), "[core]\n\texcludesFile = "+excludes+"\n")
		},
		"default global file": func(t *testing.T, home string) {
			appendFile(t, filepath.Join(home, ".config", "git", "ignore"), "outputs/\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			global(t, gitSandbox(t))
			root := excludedRepo(t)
			want := gitList(t, root, "--others", "--exclude-standard")

			kept, cache := untrackedKept(t, root, Scope{}, WalkCache{})
			if !slices.Equal(kept, want) {
				t.Errorf("walk kept %q, git keeps %q", kept, want)
			}
			// Not onlyignored: git ignores what is in it, not the
			// directory, so the walk reads it (and finds nothing to keep).
			ignored := []string{".worktrees", "outputs", "build", "gen/drop"}
			notOpened(t, cache, ignored...)

			// A rule added where no directory's mtime moves still takes
			// effect over the cached listings.
			appendFile(t, filepath.Join(root, ".git", "info", "exclude"), "work/\n")
			want = gitList(t, root, "--others", "--exclude-standard")
			kept, cache = untrackedKept(t, root, Scope{}, cache)
			if !slices.Equal(kept, want) {
				t.Errorf("after a new rule, walk kept %q, git keeps %q", kept, want)
			}
			notOpened(t, cache, append(ignored, "work")...)
		})
	}
}

// A nested repository is ignored by its own sources, not by the outer
// repository's.
func TestWalk_NestedRepositoryUsesItsOwnExcludes(t *testing.T) {
	gitSandbox(t)
	root := t.TempDir()
	gitRun(t, root, "init", "-q")
	appendFile(t, filepath.Join(root, ".git", "info", "exclude"), "outer-only/\n")

	nested := filepath.Join(root, "nested")
	writeFile(t, root, ".gitmodules", "[submodule \"nested\"]\n\tpath = nested\n\turl = ./nested\n")
	writeFile(t, nested, "outer-only/o.go", "package o\n")
	writeFile(t, nested, "inner-only/i.go", "package i\n")
	gitRun(t, nested, "init", "-q")
	appendFile(t, filepath.Join(nested, ".git", "info", "exclude"), "inner-only/\n")

	kept, cache := untrackedKept(t, root, Scope{}, WalkCache{})
	if want := []string{".gitmodules", "nested/outer-only/o.go"}; !slices.Equal(kept, want) {
		t.Errorf("walk kept %q, want %q", kept, want)
	}
	notOpened(t, cache, "nested/inner-only")
}

// .giraffe/exclude keeps the last word over a file git ignores.
func TestWalk_GiraffeExcludeStillReincludesAnIgnoredFile(t *testing.T) {
	gitSandbox(t)
	root := t.TempDir()
	gitRun(t, root, "init", "-q")
	appendFile(t, filepath.Join(root, ".git", "info", "exclude"), "*.local\n")
	writeFile(t, root, "a.local", "x\n")
	writeFile(t, root, "b.local", "x\n")

	p, ok := ParsePattern("!a.local")
	if !ok {
		t.Fatal("pattern did not parse")
	}
	kept, _ := untrackedKept(t, root, Scope{Exclude: []Pattern{p}}, WalkCache{})
	if want := []string{"a.local"}; !slices.Equal(kept, want) {
		t.Errorf("walk kept %q, want %q", kept, want)
	}
}
