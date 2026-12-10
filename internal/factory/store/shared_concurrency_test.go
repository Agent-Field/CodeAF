package store

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestConcurrentSharedListingsQueueOneFreshWalk(t *testing.T) {
	st := open(t)
	it, err := st.Create(factory.Item{Title: "before", Kind: factory.KindIssue})
	if err != nil {
		t.Fatal(err)
	}
	const readers = 12
	queued := make(chan struct{}, readers+1)
	started, release := make(chan struct{}), make(chan struct{})
	st.shared.onQueue = func() { queued <- struct{}{} }
	walks := 0
	st.shared.beforeWalk = func() {
		if !st.shared.mu.TryLock() {
			t.Error("directory walk holds the shared cache lock")
		} else {
			st.shared.mu.Unlock()
		}
		walks++
		if walks == 1 {
			close(started)
			<-release
		}
		if walks == 2 {
			if err := st.Update(it.ID, func(it *factory.Item) error { it.Title = "after"; return nil }); err != nil {
				t.Error(err)
			}
		}
	}
	type result struct {
		items []factory.Item
		err   error
	}
	first := make(chan result, 1)
	go func() { items, err := st.ListShared(); first <- result{items, err} }()
	<-started
	<-queued
	rest := make(chan result, readers)
	for range readers {
		go func() { items, err := st.ListShared(); rest <- result{items, err} }()
	}
	for range readers {
		<-queued
	}
	close(release)
	got := <-first
	if got.err != nil || len(got.items) != 1 || got.items[0].Title != "before" {
		t.Fatalf("first listing = %+v, %v", got.items, got.err)
	}
	for range readers {
		got := <-rest
		if got.err != nil || len(got.items) != 1 || got.items[0].Title != "after" {
			t.Fatalf("queued listing = %+v, %v", got.items, got.err)
		}
	}
	if got := st.shared.walks.Load(); got != 2 {
		t.Fatalf("one active walk and %d queued callers performed %d walks, want 2", readers, got)
	}
	// A caller arriving after both walks still gets its own fresh walk.
	st.shared.onQueue, st.shared.beforeWalk = nil, nil
	if _, err := st.ListShared(); err != nil {
		t.Fatal(err)
	}
	if got := st.shared.walks.Load(); got != 3 {
		t.Fatalf("later caller performed no fresh walk: %d walks, want 3", got)
	}
}
