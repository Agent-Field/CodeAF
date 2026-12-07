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
		if processHasMarker(pid, entry) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func processHasMarker(pid int, entry string) bool { return darwinproc.HasEnv(pid, entry) }

func signalCaptured(pid int, start uint64, signal syscall.Signal) bool {
	info, err := darwinproc.Task(pid)
	return err == nil && info.Start == start && info.Status != darwinproc.StatusZombie &&
		syscall.Kill(pid, signal) == nil
}

func processRelations() []processRelation {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil
	}
	rows := make([]processRelation, 0, len(procs))
	for _, p := range procs {
		info, err := darwinproc.Task(int(p.Proc.P_pid))
		if err == nil && info.Status != darwinproc.StatusZombie {
			rows = append(rows, processRelation{info.PID, info.PPID, info.PGID, info.Start})
		}
	}
	return rows
}
