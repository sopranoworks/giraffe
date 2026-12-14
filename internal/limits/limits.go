// Package limits enforces the resource ceilings the whole giraffe process
// runs under: virtual memory, open file descriptors, and wall-clock time.
// This is what makes the failure
// mode "the command dies", never "the host dies".
//
// On darwin the virtual-memory ceiling is not set: the kernel counts the
// system's shared library cache, several GiB, in every process's address
// space and refuses any RLIMIT_AS below what is already mapped, so no cap
// of a useful size could be accepted or hold there; darwin keeps the heap
// ceiling, the open-file ceiling and the timeout.
package limits

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"
)

// Config is the set of ceilings applied to the process.
type Config struct {
	VirtualMemory uint64        // bytes, RLIMIT_AS — outer backstop; not set on darwin
	HeapLimit     uint64        // bytes, GOMEMLIMIT — the meaningful heap ceiling
	OpenFiles     uint64        // count, RLIMIT_NOFILE
	Timeout       time.Duration // wall-clock budget for the invocation
	BuildTimeout  time.Duration // wall-clock budget of one that only builds the index (ForBuild)
}

// ForBuild is c for an invocation whose whole work is building or
// refreshing the index: its Timeout is c.BuildTimeout.
func (c Config) ForBuild() Config {
	c.Timeout = c.BuildTimeout
	return c
}

// The wall-clock ceilings. defaultTimeout is for a search, which
// someone is waiting on. defaultBuildTimeout is for `giraffe prepare`,
// the one command that only builds or refreshes the index, run by hand
// or detached by map: a first build grows with the repository and with
// the disk it is on, and can take minutes, so the ceiling is there to
// end a build that will never finish, not to bound one that is working.
const (
	defaultTimeout      = 30 * time.Second
	defaultBuildTimeout = 10 * time.Minute
)

// Default returns the ceilings used when no override is set.
//
// The mechanism is fixed (ulimit -v, ulimit -n, a timeout) and open
// files should be "tens, not thousands", but no number is given for
// memory or the timeout.
//
// RLIMIT_AS turns out to
// track the Go runtime's own virtual-address-space bookkeeping, not actual
// memory use. The gap between the two
// is Go's runtime reserving virtual address space for goroutine
// stacks and heap arenas (scaling with concurrency, not with real heap
// usage), not evidence of real memory pressure.
//
// 4 GiB leaves headroom for a larger repository. This is still a
// starting value.
// defaultHeapLimit (GOMEMLIMIT) is a soft ceiling, unlike
// RLIMIT_AS: the runtime GCs harder to try to stay under it, but does not
// kill the process for exceeding it. This matters for what exceeding it
// deliberately can actually show — see Enforce's comment.
//
// GOMEMLIMIT alone never fails the command: it is a scheduling pressure,
// not a hard cap. RLIMIT_AS above is what
// actually protects the host if a heap runs away.
//
// GOMEMLIMIT does not fail when the live heap is past it either: it GCs
// continuously trying to reach a goal already below the
// heap's own live floor, each collection spinning up GOMAXPROCS worker
// goroutines — expensive in its own right.
//
// The decoded-into-a-slice cache was replaced
// with a store read through mmap, specifically so entries stop being
// GC-owned.
//
// The one-time cold build is the heavier path, because it is
// not just decode any more: go/parser still builds and discards a
// full AST per file (unchanged from before), and the store's own
// build now writes every entry, every file
// record and every trigram posting in one bbolt write transaction,
// which is its own real, GC-owned, transient allocation.
//
// 384 MiB is a real but modest
// reduction from 512 MiB, bound by the rarer, heavier cold-build path
// rather than the common warm-query one. Lowering further would help
// nothing warm and cost the first run (or the run after a large pull,
// exactly what `prepare` exists to absorb) real time.
//
// The build now streams
// into bounded transactions (index.commitBatch). The
// ceiling stays: the build fits under it with room.
const defaultHeapLimit = 384 << 20 // 384 MiB

// HeapLimit (GOMEMLIMIT) is chosen separately — see defaultHeapLimit's
// own doc comment.
func Default() Config {
	return Config{
		VirtualMemory: 4 << 30, // 4 GiB
		HeapLimit:     defaultHeapLimit,
		OpenFiles:     64,
		Timeout:       defaultTimeout,
		BuildTimeout:  defaultBuildTimeout,
	}
}

// FromEnv applies Default, then overrides any field with a matching
// GIRAFFE_LIMIT_* environment variable. It exists so the ceilings can be
// exercised deliberately and tuned, without a rebuild.
func FromEnv() (Config, error) {
	cfg := Default()
	if v := os.Getenv("GIRAFFE_LIMIT_MEM_BYTES"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("GIRAFFE_LIMIT_MEM_BYTES: %w", err)
		}
		cfg.VirtualMemory = n
	}
	if v := os.Getenv("GIRAFFE_LIMIT_HEAP_BYTES"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("GIRAFFE_LIMIT_HEAP_BYTES: %w", err)
		}
		cfg.HeapLimit = n
	}
	if v := os.Getenv("GIRAFFE_LIMIT_OPEN_FILES"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("GIRAFFE_LIMIT_OPEN_FILES: %w", err)
		}
		cfg.OpenFiles = n
	}
	if v := os.Getenv("GIRAFFE_LIMIT_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("GIRAFFE_LIMIT_TIMEOUT: %w", err)
		}
		cfg.Timeout, cfg.BuildTimeout = d, d
	}
	return cfg, nil
}

// Enforce sets the process's own virtual memory and open-file ceilings —
// the effect a shell's `ulimit` has on a command it then execs, applied
// here directly since this process never re-execs itself — and returns a
// context that expires after cfg.Timeout.
//
// The virtual memory ceiling is set by setVirtualMemory, per platform:
// on darwin it is not set (see the package comment).
//
// It must be called before any real work starts. A zero Config sets zero
// ceilings and fails immediately on first use: the intended fallback for a
// misconfigured wrapper is failing loudly, not running unbounded.
func Enforce(ctx context.Context, cfg Config) (context.Context, context.CancelFunc, error) {
	if err := setVirtualMemory(cfg.VirtualMemory); err != nil {
		return nil, nil, err
	}
	// GOMEMLIMIT: a soft heap ceiling, unlike RLIMIT_AS. The
	// runtime GCs more aggressively to try to stay under it, but does not
	// kill the process for exceeding it — see the doc comment on
	// defaultHeapLimit for what this means for "exceeding it fails the
	// command" here. RLIMIT_AS above remains the hard backstop.
	debug.SetMemoryLimit(int64(cfg.HeapLimit))
	files := syscall.Rlimit{Cur: cfg.OpenFiles, Max: cfg.OpenFiles}
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &files); err != nil {
		return nil, nil, fmt.Errorf("set open-file limit to %d: %w", cfg.OpenFiles, err)
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	return ctx, cancel, nil
}

// Watch force-exits the process with a timeout message if ctx expires
// before done is closed. Call it in a goroutine right after Enforce; close
// done when the real work finishes normally. onTimeout, when not nil, is
// given the message just before the process ends, so it can be recorded.
//
// A cooperative deadline — checking ctx.Err() in loops — only bounds code
// that checks. Watch is the backstop for code that does not, or cannot (a
// single long call into a library). os.Exit ends the process immediately
// regardless of what any other goroutine is doing.
//
// GOMEMLIMIT is soft — a runaway heap under a low ceiling does
// not fail on its own, it GCs harder, which stalls the command until this
// timeout fires, so the message tells that apart from plain slowness
// (timeoutMessage).
func Watch(ctx context.Context, done <-chan struct{}, cfg Config, onTimeout func(msg string)) {
	select {
	case <-done:
	case <-ctx.Done():
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		msg := timeoutMessage(cfg, m.GCCPUFraction, runtime.GOMAXPROCS(0), m.NumGC)
		fmt.Fprint(os.Stderr, msg)
		if onTimeout != nil {
			onTimeout(msg)
		}
		os.Exit(1)
	}
}

// gcSuspectCPUs is how much processor time the garbage collector must
// have taken, in CPUs averaged over the whole run, for a timeout to be
// laid to GOMEMLIMIT. MemStats.GCCPUFraction is a share of all the
// processors the program may use, so the threshold on it is
// gcSuspectCPUs/GOMAXPROCS: the same collector working against the
// ceiling reads as a small fraction on many processors and a large one
// on few. A heap held against its ceiling keeps the collector running
// without pause, at about one processor's worth of work or a good part
// of one; a command that is merely slow spends a small part of that.
const gcSuspectCPUs = 0.5

// timeoutMessage is what Watch says: GOMEMLIMIT is named as the suspect
// only when the collector's own numbers point at it, and otherwise they
// are reported as they are.
func timeoutMessage(cfg Config, gcFraction float64, procs int, collections uint32) string {
	if gcFraction*float64(procs) >= gcSuspectCPUs {
		return fmt.Sprintf(
			"giraffe: timed out (suspect: GOMEMLIMIT=%d bytes — a low heap ceiling causes GC thrashing that surfaces as a timeout, not an allocation failure; GC CPU fraction at timeout: %.1f%%, %d collections so far)\n",
			cfg.HeapLimit, gcFraction*100, collections)
	}
	return fmt.Sprintf(
		"giraffe: timed out: the command ran out of its %s (GIRAFFE_LIMIT_TIMEOUT sets it); GC CPU fraction at timeout: %.1f%%, %d collections\n",
		cfg.Timeout, gcFraction*100, collections)
}
