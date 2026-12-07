package lease_test

import (
	"errors"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// ONE COMPUTER IS ONE CAP POOL (integrator review): a computer registered
// before and after GitHub has two registrations that a resize gives the same
// cap, and the leases were counted per registration's handle, so the computer
// ran its cap twice over. Every registration of the same person on the same
// computer now counts against one pool; another person's runner on a
// computer of the same name keeps its own.
func TestOneComputerRegisteredTwiceIsOneCapPool(t *testing.T) {
	f := setup(t)
	f.add(t, factory.Item{Assignee: "sam"})
	f.add(t, factory.Item{Assignee: "sam"})
	f.add(t, factory.Item{Assignee: "kim"})
	owners := []string{"sam", factory.LocalRunnerHandle}
	before := lease.Worker{ID: "before-github", Machine: "mbp", Handle: factory.LocalRunnerHandle, Slots: 1, Solo: true, Owners: owners}
	after := lease.Worker{ID: "after-github", Machine: "mbp", Handle: "sam", Slots: 1, Solo: true, Owners: owners}
	if _, err := f.desk.Pull(before); err != nil {
		t.Fatal(err)
	}
	if held, err := f.desk.Pull(after); !errors.Is(err, lease.ErrWorkerBusy) {
		t.Fatalf("the same computer's other registration pulled job %d (%v) past its one slot", held.Job, err)
	}
	other := lease.Worker{ID: "kims", Machine: "mbp", Handle: "kim", Slots: 1}
	if _, err := f.desk.Pull(other); err != nil {
		t.Fatalf("another person's runner was counted in this computer's pool: %v", err)
	}
}
