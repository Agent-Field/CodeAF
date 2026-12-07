package factory

import (
	"strings"
	"testing"
	"time"
)

// AN ORGANIZATION'S REMINDER says a line at a moment or on a rhythm, and is
// never work: it carries no brief, and it fires once for a moment.
func TestAnOrganizationsReminderSaysALineAtItsMoment(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	by := PersonRef{ID: "maya"}
	if _, err := NewWorkstreamOrder("ws", "or_1", WorkstreamOrderNew{Kind: OrderKindReminder, When: "in 2h"}, by, now); err == nil {
		t.Fatal("a reminder with nothing to say was made")
	}
	if _, err := NewWorkstreamOrder("ws", "or_1", WorkstreamOrderNew{Kind: OrderKindReminder, When: "in 2h", Says: "x", Does: "work"}, by, now); err == nil {
		t.Fatal("a reminder that also does work was made")
	}
	if _, err := NewWorkstreamOrder("ws", "or_1", WorkstreamOrderNew{When: "in 2h", Does: "work"}, by, now); err == nil {
		t.Fatal("work at one moment was made: work repeats")
	}
	o, err := NewWorkstreamOrder("ws", "or_1", WorkstreamOrderNew{Kind: OrderKindReminder, When: "in 2h", Says: "Send the venue the head count."}, by, now)
	if err != nil || o.Kind != OrderKindReminder || o.At == "" || o.Every != "" || o.Next != o.At || o.Does != "" || o.Title != "Send the venue the head count" {
		t.Fatalf("the reminder = %+v, %v", o, err)
	}
	fired := o.Said(now.Add(2*time.Hour), "", "")
	if fired.Runs != 1 || fired.On || fired.Next != "" || fired.LastSaid == nil || fired.LastSaid.Text != "Send the venue the head count." || fired.LastSaid.Run != 1 {
		t.Fatalf("a fired moment = %+v", fired)
	}
	every, err := NewWorkstreamOrder("ws", "or_2", WorkstreamOrderNew{Kind: OrderKindReminder, When: "every 1d", Says: "Water the plants."}, by, now)
	if err != nil {
		t.Fatal(err)
	}
	if again := every.Said(now.Add(25*time.Hour), "", ""); !again.On || again.Next == "" {
		t.Fatalf("a rhythm stopped after firing: %+v", again)
	}
	if _, err := NewWorkstreamOrder("ws", "or_3", WorkstreamOrderNew{Kind: OrderKindReminder, When: "at 2026-11-30T09:00:00Z", Says: "late"}, by, now); err == nil {
		t.Fatal("a reminder for a moment already passed was made")
	}
}

// AN ORGANIZATION'S WATCH looks only with what the server agent can run: the
// workstream's tools and the web, or Afi's own plain-words look. A command or
// files on a computer are refused in plain words, and every look names what
// one check may spend, because each check is an agent turn.
func TestAnOrganizationsWatchLooksOnlyWithWhatTheServerRuns(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	by := PersonRef{ID: "maya"}
	base := WorkstreamOrderNew{Kind: OrderKindWatch, When: "every 1h", Says: "The venue replied.", Condition: "a reply from the venue is in the files", BudgetPerRunUSD: 0.2}
	for _, c := range []struct {
		look OrderLook
		want string
	}{
		{OrderLook{Command: "ls"}, "on the organization's server"},
		{OrderLook{Files: "*.md"}, "on the organization's server"},
		{OrderLook{Tool: "gmail_search"}, "the workstream's tools"},
		{OrderLook{Tool: "ws_files", Afi: true}, "exactly one"},
		{OrderLook{}, "exactly one"},
	} {
		in := base
		look := c.look
		in.Look = &look
		_, err := NewWorkstreamOrder("ws", "or_1", in, by, now)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("look %+v: %v, want %q", c.look, err, c.want)
		}
	}
	noBudget := base
	noBudget.Look, noBudget.BudgetPerRunUSD = &OrderLook{Afi: true}, 0
	if _, err := NewWorkstreamOrder("ws", "or_1", noBudget, by, now); err == nil {
		t.Fatal("a watch with no budget per check was made")
	}
	once := base
	once.When = "in 2h"
	once.Look = &OrderLook{Afi: true}
	if _, err := NewWorkstreamOrder("ws", "or_1", once, by, now); err == nil {
		t.Fatal("a watch with no rhythm was made")
	}
	for _, look := range []OrderLook{{Tool: "ws_files"}, {Tool: "web_search", Args: []byte(`{"query":"venue"}`)}, {Afi: true}} {
		in := base
		l := look
		in.Look, in.Once = &l, true
		o, err := NewWorkstreamOrder("ws", "or_1", in, by, now)
		if err != nil || o.Kind != OrderKindWatch || o.Look == nil || !o.Once || o.Condition == "" {
			t.Fatalf("look %+v: %+v, %v", look, o, err)
		}
	}
}

// A WATCH SPEAKS ON THE CHANGE to yes, and a once-watch stops after it spoke.
func TestAnOrganizationsWatchSpeaksOnTheChange(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	o, err := NewWorkstreamOrder("ws", "or_1", WorkstreamOrderNew{Kind: OrderKindWatch, When: "every 1h", Says: "It came.", Condition: "it came",
		Look: &OrderLook{Afi: true}, BudgetPerRunUSD: 0.2, Once: true}, PersonRef{ID: "maya"}, now)
	if err != nil {
		t.Fatal(err)
	}
	quiet, spoke := o.Looked(false, "nothing yet", now.Add(time.Hour))
	if spoke || quiet.Seen != "no" || quiet.LastSaid != nil || !quiet.On {
		t.Fatalf("a no = %+v %v", quiet, spoke)
	}
	yes, spoke := quiet.Looked(true, "the venue wrote at 09:12", now.Add(2*time.Hour))
	if !spoke || yes.LastSaid == nil || yes.LastSaid.Text != "It came." || yes.LastSaid.Detail != "the venue wrote at 09:12" || yes.On {
		t.Fatalf("the change to yes = %+v %v", yes, spoke)
	}
}
