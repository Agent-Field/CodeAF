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

// THE STORE IS CLOSED UNDER THE FULL LINUX FENCE (integrator review): with
// user namespaces the store is covered and its job areas bound back. Landlock
// alone refuses a store fence instead (live9:
// TestAStoreFenceIsRefusedWhereOnlyLandlockIsAvailable).
func TestTheStoreIsClosedUnderTheFullLinuxFence(t *testing.T) {
	if !requireFence(t) {
		t.Skip(fullFenceSkip)
	}
	fenceModeInTests = func() fenceMode { return fenceFull }
	t.Cleanup(func() { fenceModeInTests = nil })
	newStoreWorld(t, nil).check(t)
}

// fullFenceSkip is why a test that runs a store fence's commands skips where
// user namespaces are blocked: Landlock alone refuses a store fence.
const fullFenceSkip = "user namespaces are not available to this user here (Ubuntu's AppArmor blocks them unless allowed), and Landlock alone refuses a store fence, so its commands cannot run; this test runs on a host that allows them"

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

// A GRANT THAT REACHES OVER THE STORE DOES NOT OPEN IT (integrator review),
// AND LANDLOCK ALONE NO LONGER RUNS A STORE FENCE AT ALL (live9): a store
// under the shared /tmp a Landlock-only fence writes is refused like any
// other, before a grant could reach over it.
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
	w := newStoreWorldIn(t, base, nil)
	if _, err := FencedSeat(w.fence).In(w.root).Exec(context.Background(), ExecRequest{Argv: []string{"/bin/sh", "-c", "cat " + w.store + "/7.json"}, Env: os.Environ()}, nil); !errors.Is(err, ErrStoreNeedsFullFence) {
		t.Fatalf("a store fence under /tmp ran under Landlock alone: %v", err)
	}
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
