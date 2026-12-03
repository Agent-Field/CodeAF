//go:build !linux && !darwin

package headless

// groupResident cannot be read here, so the memory limit never fires.
func groupResident(int) int64 { return 0 }
