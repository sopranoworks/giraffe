// lock.go decides which process may write a root's store. Two locks
// are in play. The store file has bbolt's own: shared while it is read,
// exclusive while it is written, so a store another giraffe holds for
// writing cannot be opened at all — which says nothing about what is in
// it, and is never a reason to remove or replace it. The writer lock, a
// file of its own beside the store, is held by the one process that may
// build or update it, so that a second one waits for that build instead
// of starting another.
package index

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	bolt "go.etcd.io/bbolt"
	bolterrors "go.etcd.io/bbolt/errors"
)

// lockFilename is the writer lock. It is never removed: a lock on a
// file that can be replaced under its holder locks nothing.
const lockFilename = "store.lock"

// lockPoll is how often a waiting process looks again.
const lockPoll = 50 * time.Millisecond

// errStoreBusy: another process holds the store file.
var errStoreBusy = errors.New("the store is locked by another giraffe")

// errStillBuilding ends a wait for another process's build.
var errStillBuilding = errors.New("another giraffe is still building the index; run this again when it has finished (a first build of a large repository takes minutes)")

// waiting ends a little before ctx does, when ctx has a deadline, so
// that a command which waited for another process says so itself
// instead of being ended as one that ran out of time.
func waiting(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	margin := min(time.Until(deadline)/10, time.Second)
	return context.WithDeadline(ctx, deadline.Add(-margin))
}

// pause waits one poll, or reports that the wait is over.
func pause(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return errStillBuilding
	case <-time.After(lockPoll):
		return nil
	}
}

type writerLock struct{ f *os.File }

// release gives the lock up; on a nil lock it does nothing.
func (l *writerLock) release() {
	if l != nil {
		_ = l.f.Close()
	}
}

// tryLock takes root's writer lock if no process holds it: nil, nil
// when one does.
func tryLock(root string) (*writerLock, error) {
	if err := ensureCacheDir(root); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(root, Dir, cacheDir, lockFilename), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open the writer lock: %w", err)
	}
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return &writerLock{f: f}, nil
	}
	_ = f.Close()
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, nil
	}
	return nil, fmt.Errorf("take the writer lock: %w", err)
}

// lockStore waits, until ctx's time is nearly up, for root's writer
// lock.
func lockStore(ctx context.Context, root string) (*writerLock, error) {
	ctx, cancel := waiting(ctx)
	defer cancel()
	for {
		l, err := tryLock(root)
		if l != nil || err != nil {
			return l, err
		}
		if err := pause(ctx); err != nil {
			return nil, err
		}
	}
}

// metaSpan covers the two pages at the head of a store that say what it
// is, at any page size in use.
const metaSpan = 128 << 10

// unusable reports whether err, from opening the store file at path,
// says that what is in the file is not a store: the one thing that
// justifies discarding it. Anything else — no file descriptor, no
// memory to map it, permission, I/O — says nothing about the file and
// is returned. So is a failure to read the file here: bbolt calls a
// page it could not read invalid too.
func unusable(path string, err error) (bool, error) {
	switch {
	case errors.Is(err, bolterrors.ErrInvalid),
		errors.Is(err, bolterrors.ErrVersionMismatch),
		errors.Is(err, bolterrors.ErrChecksum),
		// A file cut off inside its first two pages; bbolt has no
		// value for this one.
		strings.HasPrefix(err.Error(), "file size too small "):
	default:
		return false, err
	}
	f, openErr := os.Open(path)
	if openErr != nil {
		return false, openErr
	}
	defer f.Close()
	if _, readErr := io.CopyN(io.Discard, f, metaSpan); readErr != nil && !errors.Is(readErr, io.EOF) {
		return false, readErr
	}
	return true, nil
}

// openWriting opens the store file at path for writing, creating it if
// it is not there, and waits until ctx ends for whoever has it open. A
// file whose content is not a store (unusable) is discarded; the caller
// holds the writer lock, so no other build is writing it. A file that
// is held, or cannot be opened for any other reason, is left alone.
func openWriting(ctx context.Context, path string) (*bolt.DB, error) {
	discarded := false
	for {
		db, err := bolt.Open(path, 0o644, &bolt.Options{Timeout: 2 * lockPoll})
		switch {
		case err == nil:
			return db, nil
		case errors.Is(err, bolterrors.ErrTimeout):
			if ctx.Err() != nil {
				return nil, errStoreBusy
			}
		case discarded:
			return nil, err
		default:
			if ok, why := unusable(path, err); !ok {
				return nil, why
			}
			discarded = true
			_ = os.Remove(path)
		}
	}
}
