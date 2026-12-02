//go:build darwin

package processgroup

import (
	"os"
	"syscall"

	"github.com/Agent-Field/codeaf/internal/darwinproc"
	"golang.org/x/sys/unix"
)

// markedProcesses is every running process of this user whose environment
// holds entry, read from the kernel's argument area (kern.procargs2). Another
// user's process cannot be read and is never listed; neither is a zombie.
func markedProcesses(entry string) []int {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil
	}
	self := os.Getpid()
	var pids []int
	for _, p := range procs {
		pid := int(p.Proc.P_pid)
		if pid <= 0 || pid == self || p.Proc.P_stat == darwinproc.StatusZombie {
			continue
		}
		if darwinproc.HasEnv(pid, entry) {
			pids = append(pids, pid)
		}
	}
	return pids
}

// signalMarked signals pid only while it still holds entry.
func signalMarked(pid int, entry string, signal syscall.Signal) {
	if darwinproc.HasEnv(pid, entry) {
		_ = syscall.Kill(pid, signal)
	}
}
