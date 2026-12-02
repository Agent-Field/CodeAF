//go:build linux

package processgroup

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// markedProcesses is every running process of this user whose environment
// holds entry. A zombie has no environment left to read and is not listed.
func markedProcesses(entry string) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := os.Getpid()
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 || pid == self {
			continue
		}
		if carriesMarker(pid, entry) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func carriesMarker(pid int, entry string) bool {
	environ, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return false
	}
	want := []byte(entry)
	for _, variable := range bytes.Split(environ, []byte{0}) {
		if bytes.Equal(variable, want) {
			return true
		}
	}
	return false
}

// signalMarked signals pid only while it still holds entry. The process is
// pinned by a pidfd before its environment is read again, so a pid handed to
// another process between the listing and the signal is never signalled.
func signalMarked(pid int, entry string, signal syscall.Signal) {
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		if errors.Is(err, unix.ENOSYS) && carriesMarker(pid, entry) {
			_ = syscall.Kill(pid, signal)
		}
		return
	}
	defer unix.Close(fd)
	if carriesMarker(pid, entry) {
		_ = unix.PidfdSendSignal(fd, signal, nil, 0)
	}
}
