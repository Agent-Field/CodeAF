//go:build linux

package executor

import (
	"context"
	"errors"
	"os"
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
