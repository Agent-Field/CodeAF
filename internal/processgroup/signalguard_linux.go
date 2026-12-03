//go:build linux

package processgroup

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

// ownProcesses is every process of this user.
func ownProcesses() []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	uid := uint32(os.Getuid())
	var pids []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		info, err := os.Stat("/proc/" + entry.Name())
		if err != nil {
			continue
		}
		if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Uid == uid {
			pids = append(pids, pid)
		}
	}
	return pids
}

// processCommand is a process's name, as pkill and killall match it, and its
// command line.
func processCommand(pid int) (string, string) {
	dir := "/proc/" + strconv.Itoa(pid)
	comm, _ := os.ReadFile(dir + "/comm")
	raw, _ := os.ReadFile(dir + "/cmdline")
	line := strings.TrimSpace(strings.ReplaceAll(string(raw), "\x00", " "))
	return strings.TrimSpace(string(comm)), line
}
