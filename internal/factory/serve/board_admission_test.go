package serve

import (
	"context"
	"errors"
	"testing"
)

func TestBoardAdmissionIsBoundedFIFOAndCancellationReleases(t *testing.T) {
	g := boardAdmission{limit: 2}
	queued := make(chan struct{}, 8)
	g.onQueue = func() { queued <- struct{}{} }
	first, err := g.enter(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := g.enter(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		id    int
		leave func()
		err   error
	}
	admitted := make(chan result, 8)
	canceled, cancel := context.WithCancel(context.Background())
	for i := range 6 {
		ctx := context.Background()
		if i == 2 {
			ctx = canceled
		}
		go func() { leave, err := g.enter(ctx); admitted <- result{i, leave, err} }()
		<-queued
	}
	cancel()
	r := <-admitted
	if r.id != 2 || !errors.Is(r.err, context.Canceled) {
		t.Fatalf("canceled waiter: %+v", r)
	}
	first()
	for _, want := range []int{0, 1, 3, 4, 5} {
		r := <-admitted
		if r.id != want || r.err != nil {
			t.Fatalf("admission %d = %d, %v", want, r.id, r.err)
		}
		g.mu.Lock()
		active := g.active
		g.mu.Unlock()
		if active != 2 {
			t.Fatalf("active=%d, want 2", active)
		}
		r.leave()
	}
	second()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active != 0 || g.waiting.Len() != 0 {
		t.Fatal("admission leaked capacity")
	}
}
