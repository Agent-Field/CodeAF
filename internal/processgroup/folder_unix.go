//go:build !windows

package processgroup

import (
	"os"
	"path/filepath"
	"strings"
)

// ── WHAT A JOB LEAVES IN ITS FOLDER ────────────────────────────────────────
//
// A Factory job works in a worktree of its own, `<store>/work/<repo>-<n>`.
// The step and job markers ([StepMarkerEnv], [JobMarkerEnv]) end every process
// that carries one, but a process that never got one does not carry it: a
// runtime that starts its program with an environment of its own, a launcher
// that clears it before it detaches. After job 11 merged and job 7 was Done,
// `vite --port 5899` and a Proof step's `bash -> python3 -m http.server 5901`
// were still serving out of their job folders (t-r4vq, the third time).
//
// So when a job ends, whatever is still running with its current directory in
// the job's own folder is the job's, and is ended with everything it started.
// A person's terminal that happens to stand in that folder is not: a process
// with a controlling terminal other than the engine's own is never a root.

// ReapUnder ends every process of this user whose current directory is dir or
// inside it, with its descendants. The engine and its ancestors are never
// roots, and neither is a process held by a terminal the engine does not hold.
// It answers how many it ended; dir "" ends nothing.
func ReapUnder(dir string) int {
	dir = cleanDir(dir)
	if dir == "" || dir == string(filepath.Separator) {
		return 0
	}
	spared := ancestors()
	ownTTY, _ := processTTY(os.Getpid())
	held := func(pid int) bool {
		if spared[pid] {
			return false
		}
		if tty, ok := processTTY(pid); !ok || (tty != 0 && tty != ownTTY) {
			return false
		}
		return within(cleanDir(processCwd(pid)), dir)
	}
	tree := &MarkedTree{seen: make(map[int]uint64), holds: held, roots: func() []int {
		var roots []int
		for _, pid := range ownProcesses() {
			if held(pid) {
				roots = append(roots, pid)
			}
		}
		return roots
	}}
	return tree.Reap()
}

// cleanDir is dir absolute, with links resolved where it still exists.
func cleanDir(dir string) string {
	if dir == "" {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return filepath.Clean(dir)
}

func within(path, dir string) bool {
	return path != "" && (path == dir || strings.HasPrefix(path, dir+string(filepath.Separator)))
}

// ancestors is this process and every process above it.
func ancestors() map[int]bool {
	parents := map[int]int{}
	for _, row := range processRelations() {
		parents[row.pid] = row.parent
	}
	out := map[int]bool{}
	for pid := os.Getpid(); pid > 0 && !out[pid]; pid = parents[pid] {
		out[pid] = true
	}
	return out
}
