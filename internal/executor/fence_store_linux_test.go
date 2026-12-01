//go:build linux

package executor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/stated"
)

// THE STORE IS CLOSED UNDER EVERY LINUX FENCE (integrator review): with user
// namespaces (the store covered, its job areas bound back) and with Landlock
// alone (nothing of the store granted but its job areas).
func TestTheStoreIsClosedUnderEveryLinuxFence(t *testing.T) {
	modes := map[string]fenceMode{"landlock": fenceLandlock}
	if requireFence(t) {
		modes["full"] = fenceFull
	}
	for name, mode := range modes {
		t.Run(name, func(t *testing.T) {
			fenceModeInTests = func() fenceMode { return mode }
			t.Cleanup(func() { fenceModeInTests = nil })
			newStoreWorld(t, nil).check(t)
		})
	}
}

// A STORE THAT CANNOT BE FENCED IS NOT RUN BESIDE (integrator review): where
// this computer can apply no fence, a step whose fence closes a store is
// refused with a stated reason instead of running with the store open.
func TestAStepIsRefusedWhenItsStoreCannotBeFenced(t *testing.T) {
	w := newStoreWorld(t, nil)
	noFenceAvailable(t)
	_, err := FencedSeat(w.fence).In(w.root).Exec(context.Background(), ExecRequest{Argv: []string{"/bin/sh", "-c", "cat " + w.store + "/7.json"}, Env: os.Environ()}, nil)
	words, ok := stated.Words(err)
	if err == nil || !ok || !errors.Is(err, ErrFenceRequired) || words == "" {
		t.Fatalf("the step's command was answered %v (stated %q); want a stated refusal", err, words)
	}
}

// A GRANT THAT REACHES OVER THE STORE DOES NOT OPEN IT (integrator review):
// Landlock's grants are recursive, so the shared /tmp a Landlock-only fence
// writes, or any folder granted above the store, reached its records when the
// store sat beneath it. The closure wins: such a grant is split around the
// store, and only the job's own areas stay open.
func TestAGrantOverTheStoreDoesNotOpenItUnderLandlock(t *testing.T) {
	if fenceLimit() == FenceDegradedLine {
		t.Skip("this system cannot confine commands")
	}
	fenceModeInTests = func() fenceMode { return fenceLandlock }
	t.Cleanup(func() { fenceModeInTests = nil })
	base, err := os.MkdirTemp(tmpHome, "fence-store-under-tmp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	newStoreWorldIn(t, base, nil).check(t)
}

// THE WORKING FOLDER IS THE CLOSED ONE (integrator review): with user
// namespaces, a command starts in its checkout before the store is covered,
// so its working folder was the uncovered one, and a path read from it (the
// checkout's read-only .codeaf) missed every mount made after. The helper
// steps into the same folder again once the fence is built.
func TestAFullFenceRebasesTheWorkingFolderOntoTheFence(t *testing.T) {
	if !requireFence(t) {
		t.Skip("user namespaces are not available to this user here (Ubuntu's AppArmor blocks them unless allowed), so the full fence cannot run; this test runs on a host that allows them")
	}
	fenceModeInTests = func() fenceMode { return fenceFull }
	t.Cleanup(func() { fenceModeInTests = nil })
	w := newStoreWorld(t, nil)
	if err := os.MkdirAll(filepath.Join(w.root, ".codeaf"), 0o700); err != nil {
		t.Fatal(err)
	}
	if res := w.run(t, `echo x > .codeaf/config.json`); res.Exit == 0 {
		t.Error("a command wrote the checkout's .codeaf through its working folder")
	}
	if res := w.run(t, `cat ../../7.json`); res.Exit == 0 {
		t.Errorf("a command read the store through its working folder: %q", res.Stdout)
	}
	if res := w.run(t, `cat main.go`); res.Exit != 0 {
		t.Errorf("the checkout itself was refused: %q", res.Stderr)
	}
}
