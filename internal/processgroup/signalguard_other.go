//go:build !linux && !darwin && !windows

package processgroup

// ownProcesses cannot list processes here; a pkill or killall matches nothing
// this guard can see.
func ownProcesses() []int { return nil }

func processCommand(int) (string, string) { return "", "" }

func processCwd(int) string { return "" }

func processTTY(int) (int64, bool) { return 0, false }

// The guard has no process relations to match against on these platforms.
func rememberSignalGroup(int, []string) {}

func ownsSignalGroup(int, int, []string) bool { return false }
