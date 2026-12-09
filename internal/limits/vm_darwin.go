//go:build darwin

package limits

// virtualMemoryEnforced reports whether setVirtualMemory sets a ceiling
// on this platform.
const virtualMemoryEnforced = false

// setVirtualMemory leaves RLIMIT_AS as it is: darwin counts the shared
// library cache in the address space and refuses a limit below the size
// already mapped (see the package comment). n is ignored.
func setVirtualMemory(n uint64) error {
	return nil
}
