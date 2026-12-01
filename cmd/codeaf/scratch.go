package main

import (
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/home"
)

// scratchRootFor is where one workspace's harness machinery lives: the
// turn-by-turn recorder, job logs, `.obs` spills — everything that is not the
// work. It goes under codeaf's own state root, keyed by the workspace's base
// name, never inside or beside the directory the worker was told to work in.
//
// Every headless door that runs a leaf reaches it through this one function,
// because the doors have drifted apart once already: the `plan run` door (run.go)
// wired it and the standalone `exec` door (exec.go) did not, so exec left its
// whole machinery — `.codeaf/trace/` and the rest — as untracked files in the
// person's repository, where `git add -A` published them. The headless
// subharness door (subharness_run.go) is wired through it for the same reason.
// One home per workspace name keeps a resumed run appending to the recorders
// it wrote.
func scratchRootFor(workspaceRoot string) (string, error) {
	root := home.Join("scratch", filepath.Base(workspaceRoot))
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	return root, nil
}
