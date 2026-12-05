package exec

import (
	"context"
	"errors"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"time"
)

// KeepScratchOutOfGit keeps a workspace's in-place scratch out of `git status`
// while leaving the files where the worker and its receipts read them.
//
// `codeaf exec` is the one door whose scratch is the workspace itself, so in a
// git repository its recorder (`.codeaf/trace/`), its background-job logs
// (`.codeaf/jobs/`) and its spilled observations (`.obs/`) were untracked files
// in a person's repository (#1758). Moving them would move what the worker's own
// fenced shell reads back, so they stay and the exact folders are listed in the
// repository's exclude file instead: this checkout's alone, never committed and
// never seen by anybody else. A person's own `.codeaf/` files are not hidden.
//
// IT IS BEST EFFORT AND ANSWERS NOTHING, like the other exclude writers: a folder
// that is not a repository has nowhere to put it and needs it nowhere, and a
// repository that will not take the lines is a `git status` with the folders in
// it. The person's own lines are never rewritten; lines are appended once.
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
	held := make(map[string]bool)
	for _, line := range strings.Split(string(current), "\n") {
		held[strings.TrimSpace(line)] = true
	}
	var addition strings.Builder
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
		addition.WriteString(pattern + "\n")
	}
	if addition.Len() == 0 || os.MkdirAll(filepath.Dir(exclude), 0o755) != nil {
		return
	}
	file, err := os.OpenFile(exclude, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	lines := addition.String()
	if len(current) > 0 && current[len(current)-1] != '\n' {
		lines = "\n" + lines
	}
	// A single append leaves existing bytes intact and keeps concurrent runs
	// from interleaving their patterns.
	_, _ = file.WriteString(lines)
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
