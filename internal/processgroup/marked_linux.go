//go:build linux

package processgroup

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"strings"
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
		if processHasMarker(pid, entry) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func processHasMarker(pid int, entry string) bool {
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

// Pin the identity while signalling so a reused pid is never a target.
func signalCaptured(pid int, start uint64, signal syscall.Signal) bool {
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil && !errors.Is(err, unix.ENOSYS) {
		return false
	}
	if err == nil {
		defer unix.Close(fd)
	}
	identity, ok := readProcessStart(pid)
	state, _, live := processStateAndGroup(readStat(pid))
	if !ok || identity != start || !live || !running(state) {
		return false
	}
	if err != nil {
		return syscall.Kill(pid, signal) == nil
	}
	return unix.PidfdSendSignal(fd, signal, nil, 0) == nil
}

func processRelations() []processRelation {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var rows []processRelation
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		raw := readStat(pid)
		end := strings.LastIndexByte(raw, ')')
		fields := strings.Fields(raw[end+1:])
		if end < 0 || len(fields) < 20 || len(fields[0]) != 1 || !running(fields[0][0]) {
			continue
		}
		parent, parentErr := strconv.Atoi(fields[1])
		group, groupErr := strconv.Atoi(fields[2])
		start, startErr := strconv.ParseUint(fields[19], 10, 64)
		if parentErr == nil && groupErr == nil && startErr == nil {
			rows = append(rows, processRelation{pid, parent, group, start})
		}
	}
	return rows
}
