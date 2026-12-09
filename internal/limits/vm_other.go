//go:build !darwin

package limits

import (
	"fmt"
	"syscall"
)

// virtualMemoryEnforced reports whether setVirtualMemory sets a ceiling
// on this platform.
const virtualMemoryEnforced = true

// setVirtualMemory sets RLIMIT_AS, soft and hard, to n bytes.
func setVirtualMemory(n uint64) error {
	mem := syscall.Rlimit{Cur: n, Max: n}
	if err := syscall.Setrlimit(syscall.RLIMIT_AS, &mem); err != nil {
		return fmt.Errorf("set memory limit to %d bytes: %w", n, err)
	}
	return nil
}
