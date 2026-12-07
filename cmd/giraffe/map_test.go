package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mapRepo is a small repository: a package a whose Helper and whose
// Store's Get are called from two other packages, and a test that
// calls Helper too, which a map does not count.
func mapRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":         "module example.com/m\n\ngo 1.22\n",
		"a/a.go":         "// Package a is the shared part.\npackage a\n\n// Helper helps.\nfunc Helper() int { return 1 }\n\n// Store holds things.\ntype Store struct{}\n\n// Get gets.\nfunc (s *Store) Get() int { return 2 }\n",
		"b/b.go":         "package b\n\nimport \"example.com/m/a\"\n\ntype T struct{ store *a.Store }\n\nfunc F(t T) int { return a.Helper() + t.store.Get() }\n",
		"c/c.go":         "package c\n\nimport \"example.com/m/a\"\n\nfunc G() int { return a.Helper() }\n",
		"c/c_test.go":    "package c\n\nimport (\n\t\"testing\"\n\t\"example.com/m/a\"\n)\n\nfunc TestG(t *testing.T) { _ = a.Helper() }\n",
		"d/d.go":         "package d\n\nfunc Lonely() {}\n",
		"README.md":      "# m\n",
		"e/elsewhere.go": "package e\n\nimport \"strings\"\n\n// Get is another Get, called by nobody.\nfunc Get() bool { return strings.HasPrefix(\"a\", \"b\") }\n",
	}
	for p, c := range files {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q")
	git(t, dir, "add", ".")
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "m")
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// runMapIn runs `giraffe map` in dir and returns its exit code and what
// it printed.
func runMapIn(t *testing.T, dir string) (int, string) {
	t.Helper()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	saved := stdout.w
	stdout.w = out
	defer func() { stdout.w = saved }()
	code := run(context.Background(), []string{"map"})
	out.Seek(0, 0)
	b, _ := io.ReadAll(out)
	return code, string(b)
}

// TestMap_PrintsTheMap: the map names the
// repository, its layout, the declarations other files reach — a
// type through its members — with how many files, tests not counted,
// and ends with the one line on how to find more. It reads as a map:
// no ## section and no truncation hint.
func TestMap_PrintsTheMap(t *testing.T) {
	code, out := runMapIn(t, mapRepo(t))
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{
		"Repository map of ",
		"  a/ ",
		"a/\n",
		"a.go:4 func Helper (2) — Helper helps.",
		"a.go:7 type Store (1) — Store holds things.; most called: Get",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the map does not hold %q:\n%s", want, out)
		}
	}
	if !strings.HasSuffix(out, "\nMore: giraffe find <words> looks up any name, doc comment or path in this index.\n") {
		t.Errorf("the map does not end with the line on giraffe find:\n%s", out)
	}
	for _, not := range []string{"##", "truncated", "Lonely", "func Get"} {
		if strings.Contains(out, not) {
			t.Errorf("the map holds %q:\n%s", not, out)
		}
	}
}

// TestMap_OutsideARepository: a hook runs wherever a
// session starts; outside a git repository the map prints nothing,
// exits 0 and builds no index.
func TestMap_OutsideARepository(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package x\nfunc X() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := runMapIn(t, dir)
	if code != 0 || out != "" {
		t.Fatalf("exit %d, printed %q; want 0 and nothing", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".giraffe")); err == nil {
		t.Fatalf("an index was built outside a repository")
	}
}

// TestMap_PastTheBound: a map that is not done within
// the bound is not printed, the exit is 0, and the index build is handed
// on to a detached prepare.
func TestMap_PastTheBound(t *testing.T) {
	saved, savedBound, savedCont := buildMapFn, mapBound, continueFn
	defer func() { buildMapFn, mapBound, continueFn = saved, savedBound, savedCont }()
	handed := 0
	continueFn = func() error { handed++; return nil }
	mapBound = 50 * time.Millisecond
	buildMapFn = func(context.Context, int) string {
		time.Sleep(time.Second)
		return "late map\n"
	}
	code, out := runMapIn(t, t.TempDir())
	if code != 0 || out != "" {
		t.Fatalf("exit %d, printed %q; want 0 and nothing", code, out)
	}
	if handed != 1 {
		t.Fatalf("the build was handed on %d times, want once", handed)
	}
}

// TestMap_TakesNoArguments: map with an argument or an option prints
// nothing and exits 0 — it never fails a session — and builds nothing.
func TestMap_TakesNoArguments(t *testing.T) {
	dir := mapRepo(t)
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	for _, args := range [][]string{{"map", "x"}, {"--page", "2", "map"}, {"--query", "kind:func", "map"}} {
		if got := run(context.Background(), args); got != 0 {
			t.Errorf("run(%q) = %d, want 0", args, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".giraffe")); err == nil {
		t.Fatalf("an index was built by a map call with arguments")
	}
}
