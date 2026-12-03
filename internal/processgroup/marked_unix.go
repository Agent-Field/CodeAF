//go:build !windows

package processgroup

import (
	"os"
	"syscall"
	"time"
)

// ReapMarked ends the processes carrying name=value and their descendants.
// A launcher can clear the child's environment or start it in a new session,
// so marker matches are roots for a process-group and parent walk.
func ReapMarked(name, value string) int {
	return CaptureMarked(name, value).Reap()
}

// MarkedTree holds process identities observed while their ancestry was
// still intact. The launcher may exit before the final sweep.
type MarkedTree struct {
	// roots finds the processes the tree grows from, and holds checks one
	// again with its identity pinned; nil roots is an empty tree.
	roots func() []int
	holds func(pid int) bool
	seen  map[int]uint64
}

func CaptureMarked(name, value string) *MarkedTree {
	tree := &MarkedTree{seen: make(map[int]uint64)}
	if name != "" && value != "" {
		entry := name + "=" + value
		tree.roots = func() []int { return markedProcesses(entry) }
		tree.holds = func(pid int) bool { return processHasMarker(pid, entry) }
		tree.capture()
	}
	return tree
}

func (tree *MarkedTree) capture() {
	roots := tree.roots()
	if len(roots) == 0 && len(tree.seen) == 0 {
		return
	}
	owned := make(map[int]bool)
	for _, pid := range roots {
		if start, ok := readProcessStart(pid); ok && tree.holds(pid) {
			tree.seen[pid] = start
		}
	}
	rows := processRelations()
	groups := make(map[int]bool)
	self := os.Getpid()
	selfGroup := syscall.Getpgrp()
	for _, row := range rows {
		if start, ok := tree.seen[row.pid]; ok && row.start == start {
			owned[row.pid] = true
			if row.group > 1 && row.group != selfGroup {
				groups[row.group] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, row := range rows {
			if row.pid <= 1 || row.pid == self || owned[row.pid] {
				continue
			}
			if !owned[row.parent] && !groups[row.group] {
				continue
			}
			tree.seen[row.pid] = row.start
			owned[row.pid] = true
			if row.group > 1 && row.group != selfGroup {
				groups[row.group] = true
			}
			changed = true
		}
	}
}

type processRelation struct {
	pid, parent, group int
	start              uint64
}

// Reap gives the captured processes one second to exit after SIGTERM,
// including any more children that appeared before the grace expired.
func (tree *MarkedTree) Reap() int {
	if tree.roots == nil {
		return 0
	}
	tree.capture()
	if len(tree.seen) == 0 {
		return 0
	}
	for pid, start := range tree.seen {
		signalCaptured(pid, start, syscall.SIGTERM)
	}
	for grace := time.Now().Add(time.Second); time.Now().Before(grace); {
		live := false
		for pid, start := range tree.seen {
			live = signalCaptured(pid, start, 0) || live
		}
		if !live {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	for pass, empty := 0, 0; pass < 100 && empty < 5; pass++ {
		tree.capture()
		live := false
		for pid, start := range tree.seen {
			live = signalCaptured(pid, start, syscall.SIGKILL) || live
		}
		if live {
			empty = 0
		} else {
			empty++
		}
		time.Sleep(10 * time.Millisecond)
	}
	return len(tree.seen)
}
