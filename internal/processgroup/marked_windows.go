//go:build windows

package processgroup

// ReapMarked has nothing to do on Windows: a launch's Job Object already
// holds every process it starts, however it detaches.
func ReapMarked(name, value string) int { return 0 }
