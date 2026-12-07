//go:build linux

package executor

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/Agent-Field/codeaf/internal/stated"
)

// LANDLOCK ALONE CANNOT HOLD A STORE FENCE (integrator review of live8): it
// cannot keep a command from a container service's socket, and a container
// can mount the store. A step whose fence closes a store is refused where only
// Landlock is available, before and at each command, with a stated reason; it
// never runs with the weaker fence.
func TestAStoreFenceIsRefusedWhereOnlyLandlockIsAvailable(t *testing.T) {
	fenceModeInTests = func() fenceMode { return fenceLandlock }
	t.Cleanup(func() { fenceModeInTests = nil })
	w := newStoreWorld(t, nil)
	if err := StoreFenceEnforceable(w.fence); !errors.Is(err, ErrFenceRequired) {
		t.Fatalf("the step's fence reads as enforceable here: %v", err)
	}
	_, err := FencedSeat(w.fence).In(w.root).Exec(context.Background(), ExecRequest{Argv: []string{"/bin/sh", "-c", "cat main.go"}, Env: os.Environ()}, nil)
	words, said := stated.Words(err)
	if err == nil || !said || words == "" || !errors.Is(err, ErrFenceRequired) {
		t.Fatalf("a step's command ran under Landlock alone: %v (stated %q)", err, words)
	}
	// A fence that closes nothing still runs under Landlock, as it always has.
	open := *w.fence
	open.Closed, open.Reopened = nil, nil
	if err := StoreFenceEnforceable(&open); err != nil {
		t.Fatalf("a fence with no store reads as unenforceable: %v", err)
	}
}
