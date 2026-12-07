package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/home"
)

// ── THE FENCE AROUND A RUN NOBODY IS WATCHING ──────────────────────────────
//
// Four doors run an agent with nobody at its keyboard: a factory stage
// (factory_stage.go), `codeaf chat --once` (chatv3.go), a headless engine
// conversation, which is what --once becomes when a host already holds the
// folder (engine.go), and `codeaf exec` (exec.go). An AgentField node reaches
// codeaf through the last three. Each builds its fence here, so they agree on
// where the widening is read from and where the job's own folders live.
//
// AN INTERACTIVE CONVERSATION IS NOT FENCED. A person at the keyboard sees
// each command and has the approval gate in front of it; fencing their chat
// would change what codeaf does for every person who uses it, which is a
// separate decision from this one.

// fenceStateMaxAge is how long a job's own temp and cache folders are kept
// after they were last used; a job that has not run for this long has ended.
const fenceStateMaxAge = 14 * 24 * time.Hour

// unattendedFence is the fence for a run working in workspace under the
// profile at profileDir, or nil when the person turned it off.
func unattendedFence(workspace, profileDir string) (*executor.Fence, error) {
	return buildFence(workspace, profileDir, nil)
}

// factoryStepFence is a factory step's fence: [unattendedFence] that also
// closes the factory's store, with the step's receipt folders writable. ONLY
// A FACTORY STEP'S fence closes the store, since a closed store is refused
// where this computer can apply no fence ([executor.ErrStoreUnfenced]); the
// other unattended doors run there as they always did.
func factoryStepFence(workspace, profileDir string, receipts ...string) (*executor.Fence, error) {
	return buildFence(workspace, profileDir, factoryStoreClosed(), receipts...)
}

func buildFence(workspace, profileDir string, closed []executor.ClosedFolder, receipts ...string) (*executor.Fence, error) {
	if strings.TrimSpace(workspace) == "" {
		return nil, fmt.Errorf("codeaf does not know which folder this run works in, so it cannot keep its commands inside it")
	}
	words, err := config.JailAllowFrom(executor.RepositoryOf(workspace), profileDir)
	if err != nil {
		return nil, err
	}
	person, _ := os.UserHomeDir()
	state := home.Join("jail")
	pruneFenceState(state, fenceStateMaxAge)
	return executor.NewFence(executor.FenceOptions{
		Root:       workspace,
		Home:       person,
		CodeafHome: home.Dir(),
		// A home the person keeps apart from the command line's, the desktop
		// app's --home, must not reach the command line's secrets either.
		OtherCodeafHomes: otherCodeafHomes(person),
		StateDir:         state,
		Allow:            executor.ParseFenceAllow(person, words.Owner...),
		RepoAllow:        executor.ParseFenceAllow(person, words.Repository...),
		Receipts:         receipts,
		Canvases:         []string{deskCanvasRoot(os.Getenv, person, runtime.GOOS)},
		Closed:           closed,
	})
}

// factoryStoreClosed closes the factory's store to a fenced run: a job's
// worktree and clone live inside it ([factoryJobAreas]), beside the store's
// own records and the service's token, which are not a step's to read.
func factoryStoreClosed() []executor.ClosedFolder {
	return []executor.ClosedFolder{{Dir: v3FactoryRoot(), Open: factoryJobAreas}}
}

// otherCodeafHomes is the person's own default codeaf folder when this process
// keeps its state in a different one, and nothing otherwise. Under the desktop
// app's --home the fence hides the app's secret files and, with this, the
// command line's: they are the person's, not the app's.
func otherCodeafHomes(person string) []string {
	if person == "" {
		return nil
	}
	own, current := home.DefaultUnder(person), home.Dir()
	if home.Contains(own, current) && home.Contains(current, own) {
		return nil
	}
	return []string{own}
}

// deskCanvasRoot is the desktop app's canvas folder as its `canvas` command
// finds it (codeaf-desk docs/canvas/CONTRACT.md section 1, and the app's own
// crates/core tools_env.rs): $WORKAF_CANVAS_ROOT, else
// ~/Library/Application Support/WorkAF/canvases on a Mac, else
// $XDG_DATA_HOME/workaf/canvases (~/.local/share when that is unset or not
// absolute). "" when there is no home to find it under.
func deskCanvasRoot(getenv func(string) string, person, goos string) string {
	if root := strings.TrimSpace(getenv("WORKAF_CANVAS_ROOT")); root != "" {
		return root
	}
	if strings.TrimSpace(person) == "" {
		return ""
	}
	if goos == "darwin" {
		return filepath.Join(person, "Library", "Application Support", "WorkAF", "canvases")
	}
	data := strings.TrimSpace(getenv("XDG_DATA_HOME"))
	if data == "" || !filepath.IsAbs(data) {
		data = filepath.Join(person, ".local", "share")
	}
	return filepath.Join(data, "workaf", "canvases")
}

// fencedSeat is ctx carrying the fenced seat for a door that has no session
// (`codeaf exec`), with the one sentence a system that cannot fence owes the
// person, said once on stderr where a scripted caller reads it.
func fencedSeat(ctx context.Context, f *executor.Fence) context.Context {
	if f == nil {
		return ctx
	}
	if line := executor.FenceLimitLine(); line != "" {
		fmt.Fprintln(os.Stderr, "note: "+line)
	}
	return executor.With(ctx, executor.FencedSeat(f))
}

// pruneFenceState removes the job folders nobody has used for maxAge. A job
// folder in use is touched by every command (its temp folder), so only a job
// that ended is old. Failures are left for the next prune.
func pruneFenceState(dir string, maxAge time.Duration) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		info, err := os.Stat(filepath.Join(path, "tmp"))
		if err != nil {
			info, err = e.Info()
		}
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		// Module caches are written read-only unless -modcacherw was set, so
		// the tree is opened up before it is removed.
		_ = filepath.Walk(path, func(p string, fi os.FileInfo, err error) error {
			if err == nil && fi.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
		_ = os.RemoveAll(path)
	}
}
