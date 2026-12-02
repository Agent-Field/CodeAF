package api

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A queued job a person holds carries who and since when, apart from a
// computer's lease; a job with no kept holder carries none.
func TestAHeldQueuedJobCarriesThePersonWhoHeldIt(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	it := factory.Item{ID: 1, Repo: "o/r", Num: 7, Kind: factory.KindIssue, State: factory.StateQueued,
		Stream: &factory.Stream{Paused: true, HeldBy: "lena", HeldSince: at}}
	j := FromItem(it)
	if !j.Held || j.HeldByPerson == nil || j.HeldByPerson.Handle != "lena" || !j.HeldByPerson.Since.Equal(at) || j.HeldBy != nil {
		t.Fatalf("held %v person %+v lease %+v", j.Held, j.HeldByPerson, j.HeldBy)
	}
	it.Stream.HeldBy = ""
	if j := FromItem(it); !j.Held || j.HeldByPerson != nil {
		t.Fatalf("a hold with no kept person carried %+v", j.HeldByPerson)
	}
}
