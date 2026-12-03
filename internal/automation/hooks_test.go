package automation

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// A HOST HEARS EVERY RUN THAT ENDS on the clock it holds, without polling.
func TestOnRunDoneHearsARunThatEnds(t *testing.T) {
	var mu sync.Mutex
	var heard []Run
	stop := OnRunDone(func(run Run) {
		mu.Lock()
		defer mu.Unlock()
		heard = append(heard, run)
	})
	defer stop()
	r := startClock(t, &fakeRunner{})
	a, err := r.store.Create(reminder(time.Now().Add(-time.Second)))
	if err != nil {
		t.Fatal(err)
	}
	r.settle(t, a.ID, 1)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(heard)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(heard) != 1 || heard[0].AutomationID != a.ID || heard[0].Outcome != OutcomeDone || heard[0].Line != "time to leave" ||
		heard[0].Phase != PhaseOver || heard[0].Finished.IsZero() {
		t.Fatalf("heard %+v", heard)
	}
}

// A STALE EDIT IS REFUSED: UpdateIf saves only over the revision it read.
func TestUpdateIfRefusesAStaleRevision(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.Create(routine("1h"))
	if err != nil {
		t.Fatal(err)
	}
	a.Title = "first"
	saved, err := s.UpdateIf(a, a.Revision)
	if err != nil || saved.Title != "first" || saved.Revision != a.Revision+1 {
		t.Fatalf("update = %+v, %v", saved, err)
	}
	a.Title = "second"
	if _, err := s.UpdateIf(a, a.Revision); !errors.Is(err, ErrOrderRevision) {
		t.Fatalf("a stale update = %v, want ErrOrderRevision", err)
	}
	if got, _ := s.Get(a.ID); got.Title != "first" {
		t.Fatalf("the stale edit landed: %q", got.Title)
	}
}
