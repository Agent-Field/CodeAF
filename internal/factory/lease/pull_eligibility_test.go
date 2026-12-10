package lease_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

func TestIdleEligibilityReadsTakeNoStoreLocksAndSeeEnqueue(t *testing.T) {
	f := setup(t)
	job := f.add(t, factory.Item{Assignee: "other"})
	w := worker("worker", "sam")
	before := f.store.ExclusiveLocks()
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			ok, err := f.desk.HasEligibleWork(w, true)
			if err != nil || ok {
				t.Errorf("idle eligibility=%v, %v", ok, err)
			}
		})
	}
	wg.Wait()
	if n := f.store.ExclusiveLocks() - before; n != 0 {
		t.Fatalf("idle reads took %d store locks", n)
	}
	if err := f.store.Update(job.ID, func(it *factory.Item) error { it.Assignee = "sam"; return nil }); err != nil {
		t.Fatal(err)
	}
	ok, err := f.desk.HasEligibleWork(w, true)
	if err != nil || !ok {
		t.Fatalf("enqueue eligibility=%v, %v", ok, err)
	}
	held, err := f.desk.Pull(w)
	if err != nil || held.Job != job.ID {
		t.Fatalf("reserve=%+v, %v", held, err)
	}
	if _, err := f.desk.HasEligibleWork(w, true); !errors.Is(err, lease.ErrWorkerBusy) {
		t.Fatalf("busy worker=%v", err)
	}
	other := worker("second", "sam")
	if ok, err := f.desk.HasEligibleWork(other, true); err != nil || ok {
		t.Fatalf("held job eligible=%v, %v", ok, err)
	}
}
