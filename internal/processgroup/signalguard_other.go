//go:build !linux && !darwin && !windows

package processgroup

// ownProcesses cannot list processes here; a pkill or killall matches nothing
// this guard can see.
func ownProcesses() []int { return nil }

func processCommand(int) (string, string) { return "", "" }
