package factory

import (
	"reflect"
	"testing"
	"time"
)

// TWO LINKED MEMBERS SHARE A THREAD when each posted in the same Slack
// thread, and a TICKET when one of them filed it from Slack and the other is
// its person. Only confirmed links count, and only the people asked about.
func TestCollaborationAmongCountsSharedThreadsAndTicketsOfLinkedPeople(t *testing.T) {
	day := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	linked := map[string]string{"slack:T1:U1": "santosh", "slack:T1:U2": "abir", "slack:T1:U3": "mia"}
	items := []Item{
		{ID: 1, AuthorAccount: "slack:T1:U1", SourceThread: "slack:T1:C1:100.0", Created: day},
		{ID: 2, AuthorAccount: "slack:T1:U2", SourceThread: "slack:T1:C1:100.0", Created: day.Add(time.Hour)},
		{ID: 3, AuthorAccount: "slack:T1:U1", SourceThread: "slack:T1:C1:200.0", Created: day.Add(2 * time.Hour), Taker: "abir"},
		// An author nobody linked, and a thread only one person posted in.
		{ID: 4, AuthorAccount: "slack:T1:U9", SourceThread: "slack:T1:C1:100.0", Created: day.Add(5 * time.Hour)},
		{ID: 5, AuthorAccount: "slack:T1:U3", SourceThread: "slack:T1:C2:300.0", Created: day.Add(6 * time.Hour)},
	}
	got := CollaborationAmong(items, linked, []string{"santosh", "abir", "mia", "gone"}, "")
	want := []Collaboration{{People: []string{"abir", "santosh"}, SharedThreads: 1, SharedTickets: 1, LastAt: day.Add(2 * time.Hour)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("collaboration = %+v, want %+v", got, want)
	}
	// With "me", only the caller's own pairs: mia has none with anyone.
	if mine := CollaborationAmong(items, linked, []string{"santosh", "abir"}, "mia"); len(mine) != 0 {
		t.Fatalf("mia's pairs = %+v", mine)
	}
	// Someone not asked about is never counted.
	if none := CollaborationAmong(items, linked, []string{"santosh", "mia"}, ""); len(none) != 0 {
		t.Fatalf("pairs among santosh and mia = %+v", none)
	}
}
