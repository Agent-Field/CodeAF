package exec

import (
	"context"
	"errors"
	"io"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/filelock"
)

// KeepScratchOutOfGit keeps a workspace's in-place scratch out of `git status`
// while leaving the files where the worker and its receipts read them.
//
// `codeaf exec` is the one door whose scratch is the workspace itself, so in a
// git repository its recorder (`.codeaf/trace/`), its background-job logs
// (`.codeaf/jobs/`) and its spilled observations (`.obs/`) were untracked files
// in a person's repository (#1758). Moving them would move what the worker's own
// fenced shell reads back, so they stay and the exact folders are listed in the
// repository's local exclude file instead. The rules leave a person's other
// `.codeaf/` files alone. Hiding the scratch folders matches
// [producedSkipDir], which skips dot-directories during artifact discovery.
//
// A repository that will not take the rules can still run exec, so the write
// is best effort. Appending preserves the person's existing lines.
func (w *Workspace) KeepScratchOutOfGit() {
	if w.scratch != w.root {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	environment := scratchGitEnv()
	git := func(args ...string) (string, error) {
		//codeaf:plumbing git read of the workspace's excludes
		command := osexec.CommandContext(ctx, "git", append([]string{"--no-optional-locks"}, args...)...)
		command.Dir = w.root
		command.Env = environment
		out, err := command.Output()
		return strings.TrimRight(string(out), "\r\n"), err
	}

	// A linked worktree reads the common repository's exclude file.
	exclude, err := git("rev-parse", "--git-path", "info/exclude")
	if err != nil || exclude == "" {
		return
	}
	if !filepath.IsAbs(exclude) {
		exclude = filepath.Join(w.root, exclude)
	}
	prefix, err := git("rev-parse", "--show-prefix")
	if err != nil || strings.Contains(prefix, "\n") {
		return
	}
	prefix = scratchGitPattern.Replace(prefix)

	current, err := os.ReadFile(exclude)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return
	}
	held := scratchGitRules(current)
	var missing []string
	for _, folder := range []string{traceDir, jobsDir, obsDir} {
		path := folder + "/"
		pattern := "/" + prefix + path
		if held[pattern] {
			continue
		}
		_, err := git("check-ignore", "-q", "--", path)
		if err == nil {
			continue
		}
		var exited *osexec.ExitError
		if !errors.As(err, &exited) || exited.ExitCode() != 1 {
			return
		}
		missing = append(missing, pattern)
	}
	if len(missing) == 0 || os.MkdirAll(filepath.Dir(exclude), 0o755) != nil {
		return
	}
	file, err := os.OpenFile(exclude, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return
	}
	defer file.Close()

	// Unsupported locks leave the write best effort, but a busy lock must
	// keep other execs from appending the same rules. The second is how long
	// this run waits for another exec's append, never the room a leaf is given,
	// so it is named for what it is and stays out of the subharness table's law.
	giveUpAt := time.Now().Add(time.Second)
	for filelock.IsBusy(filelock.Lock(file, true, true)) {
		remaining := time.Until(giveUpAt)
		if remaining <= 0 {
			return
		}
		time.Sleep(min(remaining, 10*time.Millisecond))
	}

	// Another exec may have added rules during discovery. The section
	// reader uses ReadAt on the locked file to see those additions.
	info, err := file.Stat()
	if err != nil {
		return
	}
	current, err = io.ReadAll(io.NewSectionReader(file, 0, info.Size()))
	if err != nil {
		return
	}
	held = scratchGitRules(current)
	var addition strings.Builder
	for _, pattern := range missing {
		if !held[pattern] {
			addition.WriteString(pattern + "\n")
		}
	}
	if addition.Len() == 0 {
		return
	}
	lines := addition.String()
	if len(current) > 0 && current[len(current)-1] != '\n' {
		lines = "\n" + lines
	}
	// A single append keeps the rules together even without advisory locks.
	// A write that stops partway (a full disk) must not leave half a rule
	// behind: `/.codeaf/` alone would hide the person's own files there, and
	// a later run would count the scratch folders as already ignored. The file
	// is cut back to what it held before, which is best effort like the rest.
	if written, err := file.WriteString(lines); err != nil || written != len(lines) {
		_ = file.Truncate(info.Size())
	}
}

func scratchGitRules(contents []byte) map[string]bool {
	rules := make(map[string]bool)
	for line := range strings.SplitSeq(string(contents), "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimRight(line, " ")
		if len(trimmed) < len(line) {
			// Git preserves leading space and any trailing space escaped
			// by an odd number of backslashes.
			backslashes := len(trimmed) - len(strings.TrimRight(trimmed, `\`))
			if backslashes%2 != 0 {
				trimmed = line[:len(trimmed)+1]
			}
		}
		rules[trimmed] = true
	}
	return rules
}

// The prefix names a literal directory, even when its spelling has glob
// characters, comment markers, or a space at the end of a component.
var scratchGitPattern = strings.NewReplacer(
	`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`, "]", `\]`,
	"#", `\#`, "!", `\!`, " /", `\ /`,
)

// scratchGitEnv lets Git discover the workspace's own repository and ignore
// rules even when exec was launched by a Git hook in a different repository.
func scratchGitEnv() []string {
	env := os.Environ()
	kept := env[:0]
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_IMPLICIT_WORK_TREE",
			"GIT_PREFIX", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
			"GIT_NAMESPACE", "GIT_GRAFT_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE",
			"GIT_SHALLOW_FILE", "GIT_QUARANTINE_PATH", "GIT_CONFIG", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS":
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}
