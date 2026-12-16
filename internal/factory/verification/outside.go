package verification

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Agent-Field/codeaf/internal/approval"
)

// ── A SHELL COMMAND THAT RAN IN ANOTHER FOLDER IS NOT THIS STEP'S CHECK ──
//
// A check observed outside the job's checkout is kept as a diagnostic, never a
// requirement ([Check.Diagnostic]). That needs the observer to see the check,
// and it sees one only when the program is called by a name it wraps. On
// 2026-12-16 job 13's Proof compared with the base the way its brief asked, in
// a detached worktree at the pinned base, and ran
//
//	cd <scratch>/base2 && PYTHONPATH=src <job>/.venv/bin/python -m pytest …
//
// A program called by its path is not wrapped, so no check was observed and
// the shell's exit 1 counted as the step's own failure, three rounds running.
// The same command opening with a literal `cd` out of the checkout now reads
// as what it is: a run in another folder.

// RanOutside answers the folder a shell command moved to before running
// anything else, when that folder is outside dir: the command opens with
// `cd <absolute path> &&`. A relative path, a path built by the shell, or one
// inside dir is not outside.
func RanOutside(command, dir string) (string, bool) {
	if dir == "" || strings.ContainsAny(command, "\r\n") {
		return "", false
	}
	parts := approval.SplitBashCommand(command)
	if len(parts) < 2 || parts[0].Separator != "&&" {
		return "", false
	}
	words := baselineShellWords(parts[0].Command)
	if len(words) != 2 || words[0] != "cd" || !filepath.IsAbs(words[1]) {
		return "", false
	}
	to := filepath.Clean(words[1])
	if within(realPath(to), realPath(dir)) || within(to, filepath.Clean(dir)) {
		return "", false
	}
	return to, true
}

// realPath is path with its links resolved where it still exists (macOS's
// /var is /private/var), else path itself: a scratch worktree is often gone by
// the time its receipt is read.
func realPath(path string) string {
	path = filepath.Clean(path)
	var gone []string
	for at := path; ; {
		if real, err := filepath.EvalSymlinks(at); err == nil {
			return filepath.Join(append([]string{real}, gone...)...)
		}
		parent := filepath.Dir(at)
		if parent == at {
			return path
		}
		gone = append([]string{filepath.Base(at)}, gone...)
		at = parent
	}
}

func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(os.PathSeparator))
}
