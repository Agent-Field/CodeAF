package lease_test

import (
	"errors"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

func TestPersonalFallbackPrefersBusyOrganizationAndTakesOnlyMine(t *testing.T) {
	f := setup(t)
	other := f.add(t, factory.Item{Assignee: "bob"})
	mine := f.add(t, factory.Item{Assignee: "alice"})
	f.add(t, factory.Item{})
	server := lease.Worker{ID: "org", Machine: "server", Server: true, Handle: factory.ServerRunnerHandle, Team: true, Slots: 1}
	pc := lease.Worker{ID: "mac", Machine: "mac", Handle: "alice", Team: true, PreferOrganization: true, TakesUnassigned: map[string]bool{lease.EveryRepo: true}}
	idle := func(w lease.Worker) {
		t.Helper()
		if got, err := f.desk.Pull(w); !errors.Is(err, lease.ErrNoJob) {
			t.Fatalf("unexpected assignment: %+v %v", got, err)
		}
	}
	idle(pc)
	if got, err := f.desk.Pull(server); err != nil || got.Job != other.ID {
		t.Fatalf("server got %+v %v", got, err)
	}
	idle(pc)
	pc.PreferOrganization = false
	if got, err := f.desk.Pull(pc); err != nil || got.Job != mine.ID {
		t.Fatalf("fallback got %+v %v", got, err)
	}
	pc.ID = "second"
	f.add(t, factory.Item{Assignee: "bob"})
	idle(pc)
}
