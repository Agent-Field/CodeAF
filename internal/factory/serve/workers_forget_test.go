package serve

import (
	"crypto/sha256"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// A computer's quiet registrations are forgotten when it attaches again; its
// recent ones, one a lease names, and every other computer's and person's stay.
func TestAnAttachForgetsOnlyItsOwnComputersQuietRegistrations(t *testing.T) {
	now := time.Date(2026, 10, 26, 9, 0, 0, 0, time.UTC)
	s := &workerService{now: func() time.Time { return now }, credentials: map[[32]byte]registeredWorker{}}
	row := func(key, id, handle, machine string, quiet time.Duration) [32]byte {
		k := sha256.Sum256([]byte(key))
		s.credentials[k] = registeredWorker{Last: now.Add(-quiet), Worker: lease.Worker{ID: id, Handle: handle, Machine: machine}}
		return k
	}
	fresh := row("fresh", "w-new", "owner-a", "mbp", 0)
	old := row("old", "w-old", "owner-a", "mbp", 2*time.Minute)
	older := row("older", "w-older", "owner-a", "mbp", 72*time.Hour)
	recent := row("recent", "w-recent", "owner-a", "mbp", 30*time.Second)
	working := row("working", "w-working", "owner-a", "mbp", time.Hour)
	other := row("other", "w-other", "owner-a", "studio", time.Hour)
	theirs := row("theirs", "w-theirs", "owner-b", "mbp", time.Hour)

	s.forgetQuietLocked(lease.Worker{ID: "w-new", Handle: "owner-a", Machine: "mbp"}, []lease.Lease{{Worker: "w-working"}}, time.Minute)

	for name, k := range map[string][32]byte{"old": old, "older": older} {
		if _, ok := s.credentials[k]; ok {
			t.Errorf("the %s quiet registration of the same computer was kept", name)
		}
	}
	for name, k := range map[string][32]byte{"the new one": fresh, "a recent one": recent, "one a lease names": working, "another computer's": other, "another person's": theirs} {
		if _, ok := s.credentials[k]; !ok {
			t.Errorf("%s was forgotten", name)
		}
	}
}

// A RESTARTED RUNNER'S OLD ROWS GO. A restart attaches every slot again at
// once, while the replaced process's rows were heard moments before, so the
// attach keeps them; nothing looked again, and every restart left a machine's
// whole set of rows behind (15 became 30). An idle pull forgets them once they
// are quiet past the runner timeout, and keeps the live process's rows.
func TestAnIdlePullForgetsARestartedRunnersOldRows(t *testing.T) {
	now := time.Date(2026, 11, 8, 1, 0, 0, 0, time.UTC)
	h := &Handler{workers: &workerService{now: func() time.Time { return now }, credentials: map[[32]byte]registeredWorker{}}}
	s := h.workers
	row := func(key, id string) [32]byte {
		k := sha256.Sum256([]byte(key))
		s.credentials[k] = registeredWorker{Last: now, Worker: lease.Worker{ID: id, Handle: "sam", Machine: "studio"}}
		return k
	}
	old := row("old", "w-old")
	fresh := row("fresh", "w-fresh")
	// The pull right after the restart: the old row is still recent.
	h.sweepQuietRunners(lease.Worker{ID: "w-fresh", Handle: "sam", Machine: "studio"})
	if len(s.credentials) != 2 {
		t.Fatalf("a recent row was forgotten: %d rows", len(s.credentials))
	}
	// The live process keeps pulling; the old one is never heard again.
	now = now.Add(lease.OfflineAfter + heardSaveEvery + time.Second)
	s.heard(registeredWorker{Worker: lease.Worker{ID: "w-fresh"}}, now)
	h.sweepQuietRunners(lease.Worker{ID: "w-fresh", Handle: "sam", Machine: "studio"})
	if _, ok := s.credentials[old]; ok {
		t.Fatal("the restarted runner's old row was kept")
	}
	if _, ok := s.credentials[fresh]; !ok {
		t.Fatal("the live runner's row was forgotten")
	}
}
