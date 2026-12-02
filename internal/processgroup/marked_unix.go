//go:build !windows

package processgroup

import (
	"syscall"
	"time"
)

// ReapMarked ends every process whose environment holds name=value, and
// returns how many it signalled. Each is asked first (SIGTERM, so a server
// lets go of its port the way it would on Ctrl-C) and killed when it has not
// gone within a second. It keeps looking until no marked process has been
// seen for a few passes, because a wrapper may fork its last child while the
// sweep runs. A process is signalled only while it still holds the marker.
// A blank name or value reaps nothing.
func ReapMarked(name, value string) int {
	if name == "" || value == "" {
		return 0
	}
	entry := name + "=" + value
	seen := map[int]bool{}
	for _, pid := range markedProcesses(entry) {
		seen[pid] = true
		signalMarked(pid, entry, syscall.SIGTERM)
	}
	for grace := time.Now().Add(time.Second); len(seen) > 0 && time.Now().Before(grace); {
		if len(markedProcesses(entry)) == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	for pass, empty := 0, 0; pass < 100 && empty < 5; pass++ {
		pids := markedProcesses(entry)
		if len(pids) == 0 {
			empty++
		} else {
			empty = 0
		}
		for _, pid := range pids {
			seen[pid] = true
			signalMarked(pid, entry, syscall.SIGKILL)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return len(seen)
}
