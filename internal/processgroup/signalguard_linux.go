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

// processCwd is pid's current directory, or "".
func processCwd(pid int) string {
	cwd, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd")
	if err != nil {
		return ""
	}
	return cwd
}

// processTTY is pid's controlling terminal, 0 for none.
func processTTY(pid int) (int64, bool) {
	raw := readStat(pid)
	end := strings.LastIndexByte(raw, ')')
	if end < 0 {
		return 0, false
	}
	fields := strings.Fields(raw[end+1:])
	if len(fields) < 5 {
		return 0, false
	}
	tty, err := strconv.ParseInt(fields[4], 10, 64)
	return tty, err == nil
}
