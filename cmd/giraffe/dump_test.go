package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runIn runs giraffe with args in dir and returns its exit code and
// what it printed.
func runIn(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	code, out, _ := runIn2(t, dir, args...)
	return code, out
}

// runIn2 runs giraffe in dir and returns its exit code, stdout and stderr.
func runIn2(t *testing.T, dir string, args ...string) (int, string, string) {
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
	errf, err := os.CreateTemp(t.TempDir(), "err")
	if err != nil {
		t.Fatal(err)
	}
	saved, savedErr := stdout.w, stderr.w
	stdout.w, stderr.w = out, errf
	defer func() { stdout.w, stderr.w = saved, savedErr }()
	code := run(context.Background(), args)
	out.Seek(0, 0)
	b, _ := io.ReadAll(out)
	errf.Seek(0, 0)
	e, _ := io.ReadAll(errf)
	return code, string(b), string(e)
}

// At a revision and in the work tree, every tracked path is a file
// line — parsed, unparsed, excluded by a path rule, binary, or a
// submodule. stdout is the dump's path alone; stderr counts what was not
// parsed.
func TestDump_SaysWhatItDidNotRead(t *testing.T) {
	dir := t.TempDir()
	for p, c := range map[string]string{
		"go.mod":         "module m\n",
		"a.go":           "package m\n\nfunc F() {}\n",
		"notes.md":       "# n\n",
		"api.proto":      "syntax = \"proto3\";\n",
		"more.proto":     "syntax = \"proto3\";\n",
		"examples/e.go":  "package e\n",
		"lib/thing.jar":  "PK",
		"tools/launcher": "#!/bin/sh\n",
	} {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644)
	}
	git(t, dir, "init", "-q")
	git(t, dir, "add", ".")
	// a submodule: a gitlink in the index, its commit in no object store here
	git(t, dir, "update-index", "--add", "--cacheinfo", "160000,1111111111111111111111111111111111111111,vendored")
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "m")

	for _, args := range [][]string{{"dump"}, {"dump", "--rev", "HEAD"}} {
		code, out, errOut := runIn2(t, dir, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s %s", args, code, out, errOut)
		}
		// stdout is the path alone, one line: f=$(giraffe dump) is the file
		path := strings.TrimSuffix(out, "\n")
		if strings.ContainsAny(path, "\t\n") || !strings.HasSuffix(path, ".tsv") {
			t.Fatalf("%v: stdout %q, want the path alone", args, out)
		}
		// stderr is the summary: lines, time, not parsed, excluded
		f := strings.Split(strings.TrimSpace(errOut), "\t")
		if len(f) != 4 || !strings.HasSuffix(f[0], " lines") || !strings.HasSuffix(f[1], "s") {
			t.Fatalf("%v: stderr %q", args, errOut)
		}
		if want := "not parsed: 2 .proto, 1 .md, 1 .mod, 1 submodule"; f[2] != want {
			t.Errorf("%v: %q, want %q", args, f[2], want)
		}
		if want := "excluded: 3 (1 by a path rule, 2 binary)"; f[3] != want {
			t.Errorf("%v: %q, want %q", args, f[3], want)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		read := map[string]string{}
		for _, l := range strings.Split(string(b), "\n") {
			c := strings.Split(l, "\t")
			if c[0] == "file" {
				read[c[1]] = c[20]
			}
		}
		want := map[string]string{"a.go": "parsed", "notes.md": "unparsed", "api.proto": "unparsed", "more.proto": "unparsed",
			"go.mod": "unparsed", "examples/e.go": "excluded", "lib/thing.jar": "binary", "tools/launcher": "binary", "vendored": "submodule"}
		for p, w := range want {
			if read[p] != w {
				t.Errorf("%v: %s read %q, want %q", args, p, read[p], w)
			}
		}
	}
}

// A file line's blob is the git blob id of the content dumped — from
// the tree with --rev, from the file's current content in the work
// tree, so an uncommitted change shows; a submodule's is its commit.
func TestDump_Blob(t *testing.T) {
	dir := t.TempDir()
	for p, c := range map[string]string{
		"go.mod":   "module m\n",
		"a.go":     "package m\n\nfunc F() {}\n",
		"notes.md": "# n\n",
	} {
		os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644)
	}
	git(t, dir, "init", "-q")
	git(t, dir, "add", ".")
	git(t, dir, "update-index", "--add", "--cacheinfo", "160000,1111111111111111111111111111111111111111,vendored")
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "m")
	// an uncommitted change to a file giraffe does not parse
	os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# changed\n"), 0o644)

	blobs := func(args ...string) map[string]string {
		code, out := runIn(t, dir, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, out)
		}
		b, err := os.ReadFile(strings.TrimSuffix(out, "\n"))
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		for _, l := range strings.Split(string(b), "\n") {
			c := strings.Split(l, "\t")
			if len(c) == 24 && c[0] == "file" {
				m[c[1]] = c[23]
			} else if len(c) > 1 && len(c) != 24 {
				t.Fatalf("%d columns: %q", len(c), l)
			}
		}
		return m
	}
	head, work := blobs("dump", "--rev", "HEAD"), blobs("dump")
	for _, p := range []string{"a.go", "notes.md", "go.mod"} {
		if want := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD:"+p)); head[p] != want {
			t.Errorf("--rev %s: blob %q, want %q", p, head[p], want)
		}
	}
	if want := strings.TrimSpace(gitOut(t, dir, "hash-object", "notes.md")); work["notes.md"] != want || work["notes.md"] == head["notes.md"] {
		t.Errorf("work tree notes.md: %q, want %q (HEAD %q)", work["notes.md"], want, head["notes.md"])
	}
	if work["a.go"] != head["a.go"] {
		t.Errorf("a.go unchanged: %q and %q", work["a.go"], head["a.go"])
	}
	for _, m := range []map[string]string{head, work} {
		if m["vendored"] != "1111111111111111111111111111111111111111" {
			t.Errorf("submodule: %q", m["vendored"])
		}
	}
}

// gitOut runs git in dir and returns its output.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}
