package index

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
	bolterrors "go.etcd.io/bbolt/errors"
)

func storePathIn(root string) string {
	return filepath.Join(root, Dir, cacheDir, storeFilename)
}

// completeStore builds the index of a one-file tree and returns the
// root and what its store holds on disk.
func completeStore(t *testing.T) (string, []byte) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n\nfunc Kept() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	closeStore(t, mustRefresh(t, root))
	data, err := os.ReadFile(storePathIn(root))
	if err != nil {
		t.Fatal(err)
	}
	return root, data
}

func sameBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the store is gone: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the store was changed: %d bytes, was %d", len(got), len(want))
	}
}

// inBothMetaPages changes one byte of the meta of each of a store's two
// meta pages: 16 bytes of page header, then the meta.
func inBothMetaPages(data []byte, offset int) []byte {
	out := bytes.Clone(data)
	for page := range 2 {
		out[page*os.Getpagesize()+16+offset] ^= 0xff
	}
	return out
}

// What is in the file is what gets it discarded: each of these is
// reported by bbolt, is no store to a search, which leaves it, and is
// replaced by a build.
func TestOpenStore_AFileThatIsNoStoreIsDiscarded(t *testing.T) {
	_, whole := completeStore(t)
	garbage := func(n int) []byte { return bytes.Repeat([]byte("no store "), n/9+1)[:n] }
	for _, c := range []struct {
		name    string
		content []byte
		says    string // part of bbolt's error; "" for a file never opened
	}{
		{"empty", nil, ""},
		{"short", garbage(100), bolterrors.ErrInvalid.Error()},
		{"cut off in the second page", garbage(5000), "file size too small"},
		{"long", garbage(100_000), bolterrors.ErrInvalid.Error()},
		{"another version", inBothMetaPages(whole, 4), bolterrors.ErrVersionMismatch.Error()},
		{"a bad checksum", inBothMetaPages(whole, 32), bolterrors.ErrChecksum.Error()},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			if err := ensureCacheDir(root); err != nil {
				t.Fatal(err)
			}
			path := storePathIn(root)
			if err := os.WriteFile(path, c.content, 0o644); err != nil {
				t.Fatal(err)
			}
			if c.says != "" {
				db, err := bolt.Open(path, 0o644, &bolt.Options{ReadOnly: true})
				if err == nil {
					_ = db.Close()
					t.Fatal("bbolt opened it")
				}
				if !strings.Contains(err.Error(), c.says) {
					t.Fatalf("bbolt says %q, not %q", err, c.says)
				}
			}
			if _, ok, err := openStore(root, true); ok || err != nil {
				t.Errorf("openStore = ok=%v err=%v, want no store", ok, err)
			}
			sameBytes(t, path, c.content)
			s, err := createStore(root)
			if err != nil {
				t.Fatalf("createStore: %v", err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A store that may not be read is left alone by everything that opens
// one.
func TestOpenStore_AStoreThatMayNotBeReadIsKept(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	root, whole := completeStore(t)
	path := storePathIn(root)
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := openStore(root, true); ok || !errors.Is(err, os.ErrPermission) {
		t.Errorf("openStore = ok=%v err=%v", ok, err)
	}
	s, err := createStore(root)
	_ = s.Close()
	if !errors.Is(err, os.ErrPermission) {
		t.Errorf("createStore = %v", err)
	}
	// Bounded, so that a failure here ends rather than waits.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, _, err = Refresh(ctx, root, scope(), nil)
	_ = s.Close()
	if !errors.Is(err, os.ErrPermission) {
		t.Errorf("Refresh = %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	sameBytes(t, path, whole)
}

const noDescriptorsEnv = "GIRAFFE_TEST_NO_DESCRIPTORS_ROOT"

// With no file descriptor left, the store cannot be opened, and nothing
// that tries to may discard it. Removing a file takes no descriptor, so
// this is made in a process of its own.
func TestOpenStore_NoDescriptorLeftKeepsTheStore(t *testing.T) {
	if root := os.Getenv(noDescriptorsEnv); root != "" {
		withoutDescriptors(t, root)
		return
	}
	root, whole := completeStore(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestOpenStore_NoDescriptorLeftKeepsTheStore$")
	cmd.Env = append(os.Environ(), noDescriptorsEnv+"="+root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	sameBytes(t, storePathIn(root), whole)
}

func withoutDescriptors(t *testing.T, root string) {
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	limit.Cur = 64
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	var held []*os.File
	for {
		f, err := os.Open(os.DevNull)
		if err != nil {
			break
		}
		held = append(held, f)
	}
	defer func() {
		for _, f := range held {
			_ = f.Close()
		}
	}()

	// Bounded, so that a failure here ends rather than waits.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, c := range []struct {
		name string
		open func() (*Store, error)
	}{
		{"openStore for a search", func() (*Store, error) { s, _, err := openStore(root, true); return s, err }},
		{"openStore for writing", func() (*Store, error) { s, _, err := openStore(root, false); return s, err }},
		{"createStore", func() (*Store, error) { return createStore(root) }},
		{"Refresh", func() (*Store, error) { s, _, err := Refresh(ctx, root, scope(), nil); return s, err }},
	} {
		s, err := c.open()
		_ = s.Close()
		if !errors.Is(err, syscall.EMFILE) {
			t.Errorf("%s = %v, want too many open files", c.name, err)
		}
	}
}
