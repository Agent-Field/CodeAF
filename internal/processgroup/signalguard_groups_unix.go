//go:build linux || darwin

package processgroup

import (
	"slices"
	"sync"
	"syscall"
)

const maxSignalGroups = 1024

type signalGroup struct {
	start   uint64
	markers []string
}

var signalGroups = struct {
	sync.Mutex
	byID map[int]signalGroup
}{byID: make(map[int]signalGroup)}

func rememberSignalGroup(pgid int, markers []string) {
	var start uint64
	var known bool
	if len(markers) > 0 {
		start, known = readProcessStart(pgid)
	}

	signalGroups.Lock()
	defer signalGroups.Unlock()
	// A fresh launch invalidates an older record of the same group number
	// even if the new command has no marker or readable identity.
	delete(signalGroups.byID, pgid)
	if !known {
		return
	}
	if len(signalGroups.byID) >= maxSignalGroups {
		var oldest int
		var oldestStart uint64
		for id, group := range signalGroups.byID {
			if !Alive(id) {
				delete(signalGroups.byID, id)
			} else if oldest == 0 || group.start < oldestStart {
				oldest, oldestStart = id, group.start
			}
		}
		if len(signalGroups.byID) >= maxSignalGroups {
			delete(signalGroups.byID, oldest)
		}
	}
	signalGroups.byID[pgid] = signalGroup{start: start, markers: markers}
}

func ownsSignalGroup(pid, pgid int, owned []string) bool {
	signalGroups.Lock()
	defer signalGroups.Unlock()
	group, ok := signalGroups.byID[pgid]
	if !ok || !slices.ContainsFunc(group.markers, func(marker string) bool { return slices.Contains(owned, marker) }) {
		return false
	}
	if current, err := syscall.Getpgid(pid); err != nil || current != pgid {
		return false
	}
	if start, ok := readProcessStart(pgid); ok {
		if start == group.start {
			return true
		}
		delete(signalGroups.byID, pgid)
		return false
	}
	// The group ID remains reserved while a member lives. Require a missing
	// leader PID rather than treating an unreadable start time as absence.
	if syscall.Kill(pgid, 0) != syscall.ESRCH {
		return false
	}
	if !Alive(pgid) {
		delete(signalGroups.byID, pgid)
		return false
	}
	return true
}
