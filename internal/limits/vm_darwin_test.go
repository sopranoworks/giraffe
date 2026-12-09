//go:build darwin

package limits

import (
	"syscall"
	"testing"
)

// On darwin setVirtualMemory must succeed for any value and leave
// RLIMIT_AS exactly as it found it.
func TestSetVirtualMemory_DarwinLeavesAddressSpaceAlone(t *testing.T) {
	var before, after syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_AS, &before); err != nil {
		t.Fatalf("getrlimit before: %v", err)
	}
	for _, n := range []uint64{16 << 20, Default().VirtualMemory} {
		if err := setVirtualMemory(n); err != nil {
			t.Fatalf("setVirtualMemory(%d) = %v, want nil", n, err)
		}
	}
	if err := syscall.Getrlimit(syscall.RLIMIT_AS, &after); err != nil {
		t.Fatalf("getrlimit after: %v", err)
	}
	if before != after {
		t.Fatalf("RLIMIT_AS changed: before %+v, after %+v", before, after)
	}
	if virtualMemoryEnforced {
		t.Fatal("virtualMemoryEnforced is true on darwin")
	}
}
