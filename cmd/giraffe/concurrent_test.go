package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Several giraffes on one store are made with child processes: this
// test binary running main, as installed giraffe would. A builder is
// held partway by stopping its process, which keeps its locks, so what
// the others do meanwhile does not depend on how fast the machine is.
const (
	childEnv    = "GIRAFFE_TEST_MAIN"
	mapBoundEnv = "GIRAFFE_TEST_MAP_BOUND"
)

func helperMain() {
	if v := os.Getenv(mapBoundEnv); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			os.Exit(3)
		}
		mapBound = d
	}
	if os.Getenv(noDescriptorsEnv) != "" {
		holdDescriptors()
	}
	main()
	os.Exit(0)
}

type child struct {
	cmd  *exec.Cmd
	out  bytes.Buffer
	done chan struct{}
	err  error
}

func startIn(t *testing.T, dir string, env []string, args ...string) *child {
	t.Helper()
	c := &child{cmd: exec.Command(os.Args[0], args...), done: make(chan struct{})}
	c.cmd.Dir = dir
	c.cmd.Env = append(append(os.Environ(), childEnv+"=1", "XDG_CONFIG_HOME="+t.TempDir()), env...)
	c.cmd.Stdout, c.cmd.Stderr = &c.out, &c.out
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		c.err = c.cmd.Wait()
		close(c.done)
	}()
	t.Cleanup(func() {
		_ = c.cmd.Process.Signal(syscall.SIGCONT)
		<-c.done
	})
	return c
}

func (c *child) signal(t *testing.T, s syscall.Signal) {
	t.Helper()
	if err := c.cmd.Process.Signal(s); err != nil {
		t.Fatal(err)
	}
}

// wait is what c printed, once it has ended successfully.
func (c *child) wait(t *testing.T) string {
	t.Helper()
	select {
	case <-c.done:
	case <-time.After(time.Minute):
		t.Fatalf("%q did not end", c.cmd.Args[1:])
	}
	if c.err != nil {
		t.Fatalf("%q: %v\n%s", c.cmd.Args[1:], c.err, c.out.String())
	}
	return c.out.String()
}

// stillRunning fails the test if c ends within d.
func (c *child) stillRunning(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case <-c.done:
		t.Fatalf("%q did not wait for the build: %v\n%s", c.cmd.Args[1:], c.err, c.out.String())
	case <-time.After(d):
	}
}

// stopPartway starts a prepare in dir and stops it once it has
// committed a batch of its build and has more to do.
func stopPartway(t *testing.T, dir string) *child {
	t.Helper()
	c := startIn(t, dir, nil, "prepare")
	path := filepath.Join(dir, storeFile)
	for storeTx(path) <= 2 {
		select {
		case <-c.done:
			t.Fatalf("prepare ended before it could be stopped: %v\n%s", c.err, c.out.String())
		case <-time.After(time.Millisecond):
		}
	}
	c.signal(t, syscall.SIGSTOP)
	return c
}

func inode(t *testing.T, path string) uint64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Sys().(*syscall.Stat_t).Ino
}

// untouched is the store's identity, to be checked against later.
func untouched(t *testing.T, dir string) func() {
	t.Helper()
	path := filepath.Join(dir, storeFile)
	ino, tx := inode(t, path), storeTx(path)
	return func() {
		t.Helper()
		if now := inode(t, path); now != ino {
			t.Errorf("the store being built was replaced")
		}
		if now := storeTx(path); now != tx {
			t.Errorf("the store being built was written by another process: transaction %d, was %d", now, tx)
		}
	}
}

// sameAsUninterrupted checks that the index on disk in dir is the one a
// lone build of the same tree makes.
func sameAsUninterrupted(t *testing.T, dir string) {
	t.Helper()
	whole := cutTree(t, "Old")
	prepareIn(t, whole)
	if got, want := dumpIn(t, dir), dumpIn(t, whole); got != want {
		t.Errorf("the index differs from a lone build's: %d and %d bytes", len(got), len(want))
	}
}

func TestConcurrent_FindDuringABuildWaitsForIt(t *testing.T) {
	dir := cutTree(t, "Old")
	builder := stopPartway(t, dir)
	check := untouched(t, dir)

	find := startIn(t, dir, nil, "find", "Old000")
	// Longer than the second bbolt's lock is waited on.
	find.stillRunning(t, 2*time.Second)
	check()

	builder.signal(t, syscall.SIGCONT)
	if out := builder.wait(t); !strings.Contains(out, "| dispatched 300\n") {
		t.Errorf("the builder did not build the whole index:\n%s", out)
	}
	if out := find.wait(t); !strings.Contains(out, "name:Old000 kind:func path:f000.go") {
		t.Errorf("find did not answer after the build:\n%.600s", out)
	}
	sameAsUninterrupted(t, dir)
}

// A find that cannot wait long enough says why, and leaves the build
// alone.
func TestConcurrent_FindThatRunsOutOfTimeSaysABuildIsRunning(t *testing.T) {
	dir := cutTree(t, "Old")
	builder := stopPartway(t, dir)
	check := untouched(t, dir)

	find := startIn(t, dir, []string{"GIRAFFE_LIMIT_TIMEOUT=3s"}, "find", "Old000")
	select {
	case <-find.done:
	case <-time.After(time.Minute):
		t.Fatal("find did not end")
	}
	if code := find.cmd.ProcessState.ExitCode(); code != 1 || !strings.Contains(find.out.String(), "still building the index") {
		t.Errorf("exit %d\n%s", code, find.out.String())
	}
	check()

	builder.signal(t, syscall.SIGCONT)
	builder.wait(t)
	sameAsUninterrupted(t, dir)
}

func TestConcurrent_TwoPreparesBuildOnce(t *testing.T) {
	dir := cutTree(t, "Old")
	first := stopPartway(t, dir)
	check := untouched(t, dir)

	second := startIn(t, dir, nil, "prepare")
	second.stillRunning(t, 2*time.Second)
	check()

	first.signal(t, syscall.SIGCONT)
	if out := first.wait(t); !strings.Contains(out, "| dispatched 300\n") {
		t.Errorf("the first prepare did not build the whole index:\n%s", out)
	}
	if out := second.wait(t); !strings.Contains(out, "| dispatched 0\n") {
		t.Errorf("the second prepare built as well:\n%s", out)
	}
	sameAsUninterrupted(t, dir)
}

// map hands a build it has no time for to a detached prepare, and a
// find may follow within seconds.
func TestConcurrent_FindAfterMapHandsTheBuildOn(t *testing.T) {
	dir := cutTree(t, "Old")
	startIn(t, dir, []string{mapBoundEnv + "=1ms"}, "map").wait(t)

	// The map has ended: whoever holds the writer lock now is the
	// prepare it left behind.
	lock := filepath.Join(dir, lockFile)
	held := func() bool {
		f, err := os.Open(lock)
		if err != nil {
			return false
		}
		defer f.Close()
		return syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil
	}
	deadline := time.Now().Add(time.Minute)
	for !held() {
		if time.Now().After(deadline) {
			t.Fatal("the detached prepare never took the writer lock")
		}
		time.Sleep(time.Millisecond)
	}
	// Nothing the test starts may remain writing when it ends.
	t.Cleanup(func() {
		for held() {
			time.Sleep(10 * time.Millisecond)
		}
	})

	out := startIn(t, dir, nil, "find", "Old000").wait(t)
	if !strings.Contains(out, "name:Old000 kind:func path:f000.go") {
		t.Errorf("find did not answer:\n%.600s", out)
	}
	db, err := bolt.Open(filepath.Join(dir, storeFile), 0o644, &bolt.Options{ReadOnly: true, Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.View(func(tx *bolt.Tx) error {
		if tx.Bucket([]byte("meta")).Get([]byte("complete")) == nil {
			t.Error("the store is not complete")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	sameAsUninterrupted(t, dir)
}
