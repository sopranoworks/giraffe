package main

import (
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// noDescriptorsEnv has the child hold every descriptor the command's own
// limit will leave it, before the command starts.
const noDescriptorsEnv = "GIRAFFE_TEST_NO_DESCRIPTORS"

var heldOpen []*os.File

func holdDescriptors() {
	// Past limits.Default's ceiling on open files.
	for range 100 {
		f, err := os.Open(os.DevNull)
		if err != nil {
			os.Exit(3)
		}
		heldOpen = append(heldOpen, f)
	}
}

// state is everything a rewrite, a replacement or a removal of the file
// at path would change.
type state struct {
	inode uint64
	size  int64
	mtime time.Time
	sum   [sha256.Size]byte
}

func stateOf(t *testing.T, path string) state {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("the store is gone: %v", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	s := state{inode: info.Sys().(*syscall.Stat_t).Ino, size: info.Size(), mtime: info.ModTime()}
	h.Sum(s.sum[:0])
	return s
}

// failsKeeping runs the command in dir and checks that it fails for the
// reason given, leaving the store as it was.
func failsKeeping(t *testing.T, dir, reason string, env []string, args ...string) {
	t.Helper()
	path := filepath.Join(dir, storeFile)
	before := stateOf(t, path)
	c := startIn(t, dir, env, args...)
	select {
	case <-c.done:
	case <-time.After(time.Minute):
		t.Fatalf("%q did not end", args)
	}
	if code := c.cmd.ProcessState.ExitCode(); code != 1 || !strings.Contains(c.out.String(), reason) {
		t.Errorf("%q: exit %d, want 1 and %q\n%.600s", args, code, reason, c.out.String())
	}
	if after := stateOf(t, path); after != before {
		t.Errorf("%q changed the store: %+v, was %+v", args, after, before)
	}
}

// A store too large for the memory ceiling to map is a complete store
// still. It is made so by lengthening it, which bbolt disregards.
func TestKept_AStoreThatCannotBeMapped(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the memory ceiling is set on linux")
	}
	dir := cutTree(t, "Old")
	prepareIn(t, dir)
	// Just past 4 GiB, which bbolt maps as 5 GiB: the mapping alone is
	// 1 GiB over the usual 4 GiB ceiling, whatever else is mapped, and
	// the runtime has the room under it that it always has. A lower
	// ceiling leaves it too little to start its threads. The file is
	// sparse.
	if err := os.Truncate(filepath.Join(dir, storeFile), 4<<30+1<<20); err != nil {
		t.Fatal(err)
	}
	ceiling := []string{"GIRAFFE_LIMIT_MEM_BYTES=4294967296"}
	failsKeeping(t, dir, "cannot allocate memory", ceiling, "find", "Old000")
	failsKeeping(t, dir, "cannot allocate memory", ceiling, "prepare")

	// The same store answers where there is room to map it.
	room := []string{"GIRAFFE_LIMIT_MEM_BYTES=17179869184"}
	if out := startIn(t, dir, room, "find", "Old000").wait(t); !strings.Contains(out, "name:Old000 kind:func path:f000.go") {
		t.Errorf("find did not answer:\n%.600s", out)
	}
}

// The command runs out at the first file it opens, before the store.
// What the store's own openers do with no descriptor left is tested in
// internal/index.
func TestKept_AStoreWithNoDescriptorLeft(t *testing.T) {
	dir := cutTree(t, "Old")
	prepareIn(t, dir)
	env := []string{noDescriptorsEnv + "=1"}
	failsKeeping(t, dir, "too many open files", env, "find", "Old000")
	failsKeeping(t, dir, "too many open files", env, "prepare")
}

func TestKept_GarbageIsDiscardedAndRebuilt(t *testing.T) {
	dir := cutTree(t, "Old")
	prepareIn(t, dir)
	path := filepath.Join(dir, storeFile)
	for _, n := range []int{100, 5000, 100_000} {
		if err := os.WriteFile(path, []byte(strings.Repeat("x", n)), 0o644); err != nil {
			t.Fatal(err)
		}
		if out := startIn(t, dir, nil, "find", "Old000").wait(t); !strings.Contains(out, "name:Old000 kind:func path:f000.go") {
			t.Errorf("%d bytes of garbage: find did not answer:\n%.600s", n, out)
		}
	}
	sameAsUninterrupted(t, dir)
}
