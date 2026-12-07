//go:build darwin

package processgroup

import (
	"os"
	"path"
	"strings"

	"github.com/Agent-Field/codeaf/internal/darwinproc"
	"golang.org/x/sys/unix"
)

// ownProcesses is every process of this user.
func ownProcesses() []int {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil
	}
	pids := make([]int, 0, len(procs))
	for _, p := range procs {
		if pid := int(p.Proc.P_pid); pid > 0 {
			pids = append(pids, pid)
		}
	}
	return pids
}

// processCommand is a process's name, as pkill and killall match it, and its
// command line.
func processCommand(pid int) (string, string) {
	argv := darwinproc.Argv(pid)
	if len(argv) == 0 {
		return "", ""
	}
	return path.Base(argv[0]), strings.Join(argv, " ")
}

// processCwd is pid's current directory, or "".
func processCwd(pid int) string { return darwinproc.Cwd(pid) }

// processTTY is pid's controlling terminal, 0 for none (the kernel's NODEV).
func processTTY(pid int) (int64, bool) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, false
	}
	if info.Eproc.Tdev == -1 {
		return 0, true
	}
	return int64(info.Eproc.Tdev), true
}
