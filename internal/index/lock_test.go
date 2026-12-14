package index

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A store another process holds for writing is busy, not absent: asking
// for it, and asking for an empty one in its place, both leave the file
// where it is.
func TestOpenStore_ALockedStoreIsLeftAlone(t *testing.T) {
	root := t.TempDir()
	held, err := createStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	path := filepath.Join(root, Dir, cacheDir, storeFilename)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := openStore(root, true); ok || !errors.Is(err, errStoreBusy) {
		t.Errorf("openStore of a held store = ok=%v err=%v, want busy", ok, err)
	}
	if _, err := createStore(root); !errors.Is(err, errStoreBusy) {
		t.Errorf("createStore over a held store = %v, want busy", err)
	}

	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("the held store was replaced")
	}
}

// An unfinished store is emptied where it is, not removed: a process
// that has the file open keeps the file that is on disk.
func TestCreateStore_EmptiesTheFileInPlace(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, Dir, cacheDir, storeFilename)
	first, err := createStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := createStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("the store was replaced, not emptied")
	}
}
