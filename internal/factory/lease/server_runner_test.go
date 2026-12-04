package lease_test

import (
	"errors"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// THE ORGANIZATION'S SERVER RUNNER takes any member's job, and only a member's:
// a job with nobody behind it has nobody to run as. A personal runner's rule
// is unchanged beside it.
func TestServerRunnerTakesAnyMembersJobAndNoUnassignedWork(t *testing.T) {
	f := setup(t)
	unassigned := f.add(t, factory.Item{Author: "reporter"})
	server := lease.Worker{ID: "server", Handle: factory.ServerRunnerHandle, Machine: "org", Server: true, TakesUnassigned: map[string]bool{lease.EveryRepo: true}}
	if _, err := f.desk.Pull(server); !errors.Is(err, lease.ErrNoJob) {
		t.Fatalf("server runner took unassigned work: %v", err)
	}
	f.state(t, unassigned.ID, factory.StateQueued)

	sams := f.add(t, factory.Item{Starter: "sam"})
	held, err := f.desk.Pull(server)
	if err != nil || held.Job != sams.ID {
		t.Fatalf("server runner pull of a member's job: %+v, %v", held, err)
	}

	// A person's runner still takes only that person's jobs.
	ana := f.add(t, factory.Item{Starter: "ana"})
	other := worker("laptop", "sam")
	other.TakesUnassigned = map[string]bool{lease.EveryRepo: true}
	if got, err := f.desk.Pull(other); err == nil && got.Job == ana.ID {
		t.Fatalf("a personal runner took another member's job")
	}
}

// A Server flag on a worker whose handle is a person's is refused: the
// server runner's identity is the reserved service name alone.
func TestServerFlagOnAPersonIsNotAServerRunner(t *testing.T) {
	f := setup(t)
	f.add(t, factory.Item{Starter: "ana"})
	fake := lease.Worker{ID: "fake", Handle: "sam", Machine: "laptop", Server: true}
	if _, err := f.desk.Pull(fake); !errors.Is(err, lease.ErrNoJob) {
		t.Fatalf("a person's worker with Server set took another member's job: %v", err)
	}
}
