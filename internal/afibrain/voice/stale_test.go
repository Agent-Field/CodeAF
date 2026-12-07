package voice

import (
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// A value is stale only when no current value still says it: a status that
// grows ("confirmed" → "confirmed; overlaps the planning day") keeps its old
// words true, and a value that came back (A → B → A) is current again.
func TestStaleValuesAreTheOnesNoCurrentValueStillSays(t *testing.T) {
	inv := time.Date(2026, 3, 7, 11, 0, 0, 0, time.UTC)
	hist := []ab.Fact{
		{Slot: "status", Value: "confirmed", InvalidAt: &inv},
		{Slot: "status", Value: "confirmed; overlaps Planning day Wed 11 Mar"},
		{Slot: "outbound", Value: "QX140 Tue 10 Mar 11:05 AM", InvalidAt: &inv},
		{Slot: "outbound", Value: "QX902 Tue 10 Mar 12:30 PM"},
		{Slot: "seat", Value: "14C", InvalidAt: &inv},
		{Slot: "seat", Value: "22A", InvalidAt: &inv},
		{Slot: "seat", Value: "14C"},
		{Slot: "start_at", Value: "2:00 PM", InvalidAt: &inv},
		{Slot: "start_at", Value: "12:00 PM"},
	}
	got := StaleValues(hist)
	if len(got) != 3 || got[0] != "QX140 Tue 10 Mar 11:05 AM" || got[1] != "22A" || got[2] != "2:00 PM" {
		t.Fatalf("stale values: %q", got)
	}
	it := ab.Item{Kind: ab.ItemDelta, Head: []ab.Segment{ab.T("Changed: status confirmed → confirmed; overlaps Planning day Wed 11 Mar")}}
	if vs := LintProse(ab.Plain(it.Head), Update, ProseContext{Superseded: got}); len(vs) != 0 {
		t.Fatalf("a grown status reads as a leak: %v", vs)
	}
}
