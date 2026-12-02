//go:build !windows && !linux && !darwin

package processgroup

import "syscall"

// markedProcesses cannot read another process's environment here; a step's
// end still ends its process group.
func markedProcesses(string) []int { return nil }

func signalMarked(int, string, syscall.Signal) {}
