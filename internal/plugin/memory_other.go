//go:build !linux

package plugin

// residentBytes is 0 (not known): plugins run on Linux only (ECO-2).
func residentBytes(string) uint64 { return 0 }
