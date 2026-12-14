package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/sopranoworks/giraffe/internal/limits"
)

// A build cut short is made with a child process: this test binary,
// running prepare under the ceilings and ended by limits.Watch, the way
// a timeout ends it. So that the cut lands partway on any machine, the
// child's context is cancelled once the store has committed a batch,
// not after a fixed time.
const cutAfterEnv = "GIRAFFE_TEST_CUT_AFTER_TX"

const (
	storeFile = ".giraffe/cache/store.bolt"
	lockFile  = ".giraffe/cache/store.lock"
)

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) != "" {
		helperMain()
	}
	if v := os.Getenv(cutAfterEnv); v != "" {
		helperCutShort(v)
	}
	os.Exit(m.Run())
}

func helperCutShort(after string) {
	last, err := strconv.ParseUint(after, 10, 64)
	if err != nil {
		os.Exit(3)
	}
	cfg := limits.Default().ForBuild()
	ctx, cancel, err := limits.Enforce(context.Background(), cfg)
	if err != nil {
		os.Exit(3)
	}
	done := make(chan struct{})
	go limits.Watch(ctx, done, cfg, nil)
	go func() {
		for storeTx(storeFile) <= last {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	run(ctx, []string{"prepare"})
	os.Exit(0) // must not be reached
}

// storeTx is the id of the last transaction committed to the bbolt file
// at path, read from its two meta pages without opening it, which the
// writer's lock would not allow; 0 while there is no such file.
func storeTx(path string) (tx uint64) {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	for page := range 2 {
		// A page header is 16 bytes; in the meta that follows it the
		// magic number is first and the transaction id 48 bytes in.
		var meta [72]byte
		if _, err := f.ReadAt(meta[:], int64(page*os.Getpagesize())); err != nil {
			return 0
		}
		if binary.NativeEndian.Uint32(meta[16:]) == 0xED0CDAED {
			tx = max(tx, binary.NativeEndian.Uint64(meta[64:]))
		}
	}
	return tx
}

const cutFiles = 300

// cutTree writes a repository whose index takes several batches: every
// file declares one function, named prefix and the file's number, under
// a long doc comment.
func cutTree(t *testing.T, prefix string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q")
	rewriteCutTree(t, dir, prefix)
	git(t, dir, "add", ".")
	return dir
}

// rewriteCutTree writes the files and stages nothing: an update by
// editing, which leaves the git index, and so the enumeration cache, as
// they were. Only the complete mark then tells a half-written store.
func rewriteCutTree(t *testing.T, dir, prefix string) {
	t.Helper()
	doc := strings.Repeat("// Nothing about this function is worth knowing, at some length.\n", 1600)
	for i := range cutFiles {
		src := fmt.Sprintf("package repo\n\n%sfunc %s%03d() {}\n", doc, prefix, i)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d.go", i)), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func prepareIn(t *testing.T, dir string) {
	t.Helper()
	if code, out := runIn(t, dir, "prepare"); code != 0 {
		t.Fatalf("prepare: exit %d\n%s", code, out)
	}
}

func dumpIn(t *testing.T, dir string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "dump.tsv")
	if code, text := runIn(t, dir, "dump", "-o", out); code != 0 {
		t.Fatalf("dump: exit %d\n%s", code, text)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// cutShort runs prepare in dir in a child that is ended after the first
// batch committed past transaction last, and checks that the store left
// behind holds part of the build and no complete mark. It returns how
// many files the store holds, and how many enumeration and walk caches.
func cutShort(t *testing.T, dir string, last uint64) (filesStored, caches int) {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), cutAfterEnv+"="+strconv.FormatUint(last, 10))
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 1 || !strings.Contains(string(out), "giraffe: timed out") {
		t.Fatalf("the child was not ended by the timeout: %v\n%s", err, out)
	}

	db, err := bolt.Open(filepath.Join(dir, storeFile), 0o644, &bolt.Options{ReadOnly: true, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.View(func(tx *bolt.Tx) error {
		if tx.Bucket([]byte("meta")).Get([]byte("complete")) != nil {
			t.Fatal("the store of a build cut short carries the complete mark")
		}
		filesStored = tx.Bucket([]byte("files")).Stats().KeyN
		caches = tx.Bucket([]byte("enum")).Stats().KeyN
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if filesStored == 0 {
		t.Fatal("cut before anything was committed: not partway")
	}
	return filesStored, caches
}

// giraffeFiles is every file under dir's .giraffe.
func giraffeFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	if err := filepath.WalkDir(filepath.Join(dir, ".giraffe"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		files = append(files, filepath.ToSlash(rel))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	return files
}

func TestCutShort_FirstBuildIsRebuilt(t *testing.T) {
	cut, whole := cutTree(t, "Old"), cutTree(t, "Old")

	// Creating the store is transaction 2; the first batch is 3.
	stored, caches := cutShort(t, cut, 2)
	if stored >= cutFiles {
		t.Fatalf("the store already holds all %d files: not partway", stored)
	}
	// The walk and enumeration caches go in with the complete mark.
	if caches != 0 {
		t.Errorf("a first build cut short had written %d caches", caches)
	}
	if got, want := giraffeFiles(t, cut), []string{".giraffe/.gitignore", storeFile, lockFile}; !slices.Equal(got, want) {
		t.Errorf("a build cut short left %q, want %q", got, want)
	}

	prepareIn(t, cut)
	prepareIn(t, whole)
	if got, want := dumpIn(t, cut), dumpIn(t, whole); got != want {
		t.Errorf("the rebuilt index differs from an uninterrupted one: %d and %d bytes", len(got), len(want))
	}
}

func TestCutShort_UpdateIsRebuilt(t *testing.T) {
	cut, whole := cutTree(t, "Old"), cutTree(t, "Old")
	prepareIn(t, cut)
	prepareIn(t, whole)
	rewriteCutTree(t, cut, "Renamed")
	rewriteCutTree(t, whole, "Renamed")

	cutShort(t, cut, storeTx(filepath.Join(cut, storeFile)))

	prepareIn(t, cut)
	prepareIn(t, whole)
	if got, want := dumpIn(t, cut), dumpIn(t, whole); got != want {
		t.Errorf("the rebuilt index differs from an uninterrupted one: %d and %d bytes", len(got), len(want))
	}
}

// findsIn checks that find in dir names the declaration name, in file
// number n, as a declaration: a name the index cannot reach still turns
// up as text in the file, which is not an answer from the index.
func findsIn(t *testing.T, dir, name string, n int) {
	t.Helper()
	word := fmt.Sprintf("%s%03d", name, n)
	want := fmt.Sprintf("name:%s kind:func path:f%03d.go", word, n)
	if code, out := runIn(t, dir, "find", word); code != 0 || !strings.Contains(out, want) {
		t.Errorf("find did not answer %q: exit %d\n%.600s", want, code, out)
	}
}

// find is run on the store as the cut left it: it must answer from the
// tree. A batch commits entries ahead of their name postings, so the
// first file, which the store has taken, is as much at risk as the
// last, which it never got.
func TestCutShort_FindDoesNotAnswerFromIt(t *testing.T) {
	ends := []int{0, cutFiles - 1}

	first := cutTree(t, "Old")
	cutShort(t, first, 2)
	for _, n := range ends {
		findsIn(t, first, "Old", n)
	}

	update := cutTree(t, "Old")
	prepareIn(t, update)
	rewriteCutTree(t, update, "Renamed")
	cutShort(t, update, storeTx(filepath.Join(update, storeFile)))
	for _, n := range ends {
		findsIn(t, update, "Renamed", n)
		old := fmt.Sprintf("Old%03d", n)
		if code, out := runIn(t, update, "find", old); code != 0 || strings.Contains(out, "func "+old) {
			t.Errorf("find named a declaration the tree no longer has: exit %d\n%s", code, out)
		}
	}
}
