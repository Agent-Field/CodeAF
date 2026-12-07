package factory

import (
	"testing"
	"time"
)

// A person's hold on a queued job names them only while that hold stands: a
// job not held in the queue keeps no holder, and lifting the hold forgets it.
func TestAQueueHoldNamesItsPersonOnlyWhileItStands(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	it := Item{ID: 1, State: StateQueued, Stream: &Stream{Paused: true}}
	MarkQueueHold(&it, "@Lena", at)
	if by, since, ok := QueueHoldOf(it); !ok || by != "lena" || !since.Equal(at) {
		t.Fatalf("hold %q %v %v", by, since, ok)
	}
	running := it
	running.State = StateRunning
	if _, _, ok := QueueHoldOf(running); ok {
		t.Fatal("a running job read as held in the queue")
	}
	ClearQueueHold(&it)
	if _, _, ok := QueueHoldOf(it); ok {
		t.Fatal("a lifted hold still names its person")
	}
	free := Item{ID: 2, State: StateQueued, Stream: &Stream{}}
	MarkQueueHold(&free, "lena", at)
	if free.Stream.HeldBy != "" {
		t.Fatal("a job not held was marked held by a person")
	}
}
