package run

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/policy"
)

// Two mails about one booking that the model keyed differently are one
// case: the booking reference, the travel kind's identifying slot, joins
// them, whatever each mail's key or title says.
func TestOneBookingIsOneCaseWhateverItsKeys(t *testing.T) {
	g := newRig(t)
	g.model.answers["Booking confirmed"] = `{"kind":"travel","importance":1,"topic":{"key":"carrier-zk41p","title":"Lisbon trip","match":null},
"facts":[{"slot":"booking","value":"ZK41P","confidence":0.9},{"slot":"status","value":"confirmed","confidence":0.9}],"confidence":0.9}`
	g.model.answers["Seat change"] = `{"kind":"travel","importance":1,"topic":{"key":"flight-tp1350-seat","title":"Flight TP1350","match":null},
"facts":[{"slot":"booking","value":"zk 41p","confidence":0.9},{"slot":"status","value":"seat 22A","confidence":0.9}],"confidence":0.9}`
	g.src.push(mail("m-1", "Booking confirmed", "Ref ZK41P.", nil, g.now))
	g.step()
	g.src.push(mail("m-2", "Seat change on your flight", "Ref ZK 41P, seat 22A.", nil, g.now.Add(time.Hour)))
	g.step()
	open := g.openThreads()
	if len(open) != 1 {
		t.Fatalf("%d threads for one booking", len(open))
	}
	if f, ok := open[0].CurrentFact("status"); !ok || f.Value != "seat 22A" {
		t.Fatalf("status %+v", f)
	}
}

// A start time is a deadline whether or not the model named one: a question
// about a meeting that starts within the ping window pings, with no
// deadline in the answer, because the meeting's start slot dates the case.
func TestADatedStartIsTheDeadlineWhenTheModelNamesNone(t *testing.T) {
	g := newRig(t)
	g.model.answers["Room changed"] = `{"kind":"meeting_prep","importance":2,"needs_you":true,"topic":{"key":"review-q4","title":"Quarterly review","match":null},
"facts":[{"slot":"start_at","value":"2026-11-23T13:00:00-05:00","confidence":0.9}],
"question":"The review moved rooms and the deck is missing. Send it now?","options":["Send the deck","Present without it"],"confidence":0.9}`
	g.src.push(mail("m-room", "Room changed for the review", "Deck missing; starts at 1 PM.", nil, g.now))
	if res := g.step(); res.Pings != 1 {
		t.Fatalf("step = %+v, want the start within the hour to ping", res)
	}
}

// The replay keeps the person's own quiet hours: a critical cancellation at
// 07:30 whose rebooking leaves in the afternoon waits for the end of quiet
// hours at 08:00, and pings at once for a person whose quiet hours end at 07:00.
func TestAReplayKeepsThePersonsQuietHours(t *testing.T) {
	early := strings.ReplaceAll(slice, "2026-11-29T11:54:00-05:00", "2026-11-29T07:30:00-05:00")
	path := filepath.Join(t.TempDir(), "slice.jsonl")
	if err := os.WriteFile(path, []byte(early), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		quiet policy.Window
		pings int
	}{{policy.Window{}, 0}, {policy.Window{StartHour: 21, EndHour: 7}, 1}} {
		m, err := RunReplay(context.Background(), path, filepath.Join(t.TempDir(), "none.cassette.jsonl"),
			ReplayOptions{Dir: t.TempDir(), Rates: testRates, QuietHours: c.quiet})
		if err != nil {
			t.Fatal(err)
		}
		if m.Pings != c.pings {
			t.Fatalf("quiet hours %+v: %d pings, want %d", c.quiet, m.Pings, c.pings)
		}
	}
}

// A slot's local time is read on the person's clock: "1:00 PM" in a start
// slot ends at 1 PM where the person is, not at 1 PM UTC.
func TestASlotTimeIsReadOnThePersonsClock(t *testing.T) {
	g := newRig(t)
	g.model.answers["Review moved"] = `{"kind":"meeting_prep","importance":1,"topic":{"key":"review-q4","title":"Quarterly review","match":null},
"facts":[{"slot":"start_at","value":"Mon 23 Nov 1:00 PM","confidence":0.9}],"confidence":0.9}`
	g.src.push(mail("m-moved", "Review moved", "Now at 1:00 PM.", nil, g.now))
	g.step()
	open := g.openThreads()
	if len(open) != 1 {
		t.Fatalf("%d threads", len(open))
	}
	f, ok := open[0].CurrentFact("start_at")
	want := time.Date(2026, 11, 23, 13, 0, 0, 0, toronto)
	if !ok || f.ValidTo == nil || !f.ValidTo.Equal(want) {
		t.Fatalf("start_at %+v, want it to end at %v", f, want)
	}
}
