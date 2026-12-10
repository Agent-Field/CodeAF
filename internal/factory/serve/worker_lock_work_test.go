package serve

import (
	"crypto/sha256"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

func TestQuietRunnerRateWindowTakesNoWriteLocks(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s := &workerService{now: func() time.Time { return now }, credentials: map[[32]byte]registeredWorker{}}
	h := &Handler{workers: s}
	worker := lease.Worker{ID: "live", Handle: "sam", Machine: "mac"}
	h.sweepQuietRunners(worker)
	before := s.sweepWriteLocks.Load()
	for range 100 {
		h.sweepQuietRunners(worker)
	}
	if got := s.sweepWriteLocks.Load() - before; got != 0 {
		t.Fatalf("rate-limited pulls took %d write locks, want zero", got)
	}
	now = now.Add(heardSaveEvery)
	h.sweepQuietRunners(worker)
	if got := s.sweepWriteLocks.Load() - before; got != 1 {
		t.Fatalf("due sweep took %d write locks, want one", got)
	}
	now = now.Add(-time.Hour)
	h.sweepQuietRunners(worker)
	if got := s.sweepWriteLocks.Load() - before; got != 2 {
		t.Fatalf("backwards clock took %d write locks, want two total", got)
	}
}

func TestExecutionCapacityReadsNoWorkerRegistry(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s := &workerService{now: func() time.Time { return now }, credentials: map[[32]byte]registeredWorker{}}
	h := &Handler{workers: s}
	key := sha256.Sum256([]byte("slot"))
	s.credentials[key] = registeredWorker{Last: now, Attached: now, Slots: 2, Worker: lease.Worker{ID: "slot", Handle: "sam", Machine: "mac"}}
	if err := s.saveRegistry(); err != nil {
		t.Fatal(err)
	}
	before := s.capacityRegistryReads.Load()
	s.mu.Lock()
	defer s.mu.Unlock()
	for range 100 {
		got := h.executionCapacity([]lease.Lease{{Handle: "sam", Machine: "mac"}})
		if len(got) != 1 || got[0].slots != 2 || got[0].used != 1 {
			t.Fatalf("capacity = %+v", got)
		}
	}
	if got := s.capacityRegistryReads.Load() - before; got != 0 {
		t.Fatalf("capacity read the locked registry %d times, want zero", got)
	}
}

func TestExecutionCapacitySnapshotRefreshesWorkerFacts(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s := &workerService{now: func() time.Time { return now }, credentials: map[[32]byte]registeredWorker{}}
	h := &Handler{workers: s}
	key := sha256.Sum256([]byte("slot"))
	row := registeredWorker{Last: now, Attached: now, Slots: 2, Worker: lease.Worker{ID: "slot", Handle: "sam", Machine: "mac"}}
	update := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.credentials[key] = row
		if err := s.saveRegistry(); err != nil {
			t.Fatal(err)
		}
	}
	check := func(slots int) {
		t.Helper()
		got := h.executionCapacity(nil)
		if slots == 0 {
			if len(got) != 0 {
				t.Fatalf("unavailable worker has capacity: %+v", got)
			}
			return
		}
		if len(got) != 1 || got[0].slots != slots {
			t.Fatalf("capacity = %+v, want %d slots", got, slots)
		}
	}
	update()
	check(2)
	original := s.capacity.Load()
	row.Slots = 4
	update()
	check(4)
	if original.rows[0].slots != 2 {
		t.Fatal("publication mutated a previous snapshot")
	}
	row.Asleep = true
	update()
	check(0)
	s.mu.Lock()
	s.wakeMachineLocked(row.Worker)
	if err := s.saveRegistry(); err != nil {
		t.Fatal(err)
	}
	s.mu.Unlock()
	check(4)
	row.Asleep = false
	row.Needs = "git"
	update()
	check(0)
	row.Needs = ""
	update()
	check(4)
	now = now.Add(lease.OfflineAfter)
	check(0)
	s.heard("slot", now)
	check(4)
	s.mu.Lock()
	delete(s.credentials, key)
	if err := s.saveRegistry(); err != nil {
		t.Fatal(err)
	}
	s.mu.Unlock()
	check(0)
}

func TestExecutionCapacityConcurrentPublication(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s := &workerService{now: func() time.Time { return now }, credentials: map[[32]byte]registeredWorker{}}
	h := &Handler{workers: s}
	key := sha256.Sum256([]byte("slot"))
	s.credentials[key] = registeredWorker{Last: now, Attached: now, Slots: 2, Worker: lease.Worker{ID: "slot", Handle: "sam", Machine: "mac"}}
	if err := s.saveRegistry(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				got := h.executionCapacity(nil)
				if len(got) != 1 || got[0].slots != 2 {
					t.Errorf("capacity = %+v", got)
					return
				}
			}
		})
	}
	for i := range 100 {
		s.heard("slot", now.Add(time.Duration(i+1)*time.Millisecond))
	}
	wg.Wait()
}
