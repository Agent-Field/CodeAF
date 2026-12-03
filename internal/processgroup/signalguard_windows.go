//go:build windows

package processgroup

// signalRefusal has no process table to read on Windows, where an agent's
// commands are held by their Job Object instead.
func signalRefusal(string, []string, int) string { return "" }
