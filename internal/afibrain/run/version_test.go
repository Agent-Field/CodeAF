package run

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func boardJSON(start, validTo string, match bool) string {
	m := "null"
	if match {
		m = `"mtg:board-prep"`
	}
	return `{"kind":"meeting_prep","needs_you":false,"importance":1,"topic":{"key":"mtg:board-prep","title":"Board prep sync","match":` + m + `},
"facts":[{"slot":"start_at","value":"` + start + `","valid_to":"` + validTo + `","confidence":0.9}],"confidence":0.9}`
}

func event(ext, version, subject string, at time.Time) ab.Signal {
	return ab.Signal{Source: ab.SourceGmail, ExternalID: ext, Version: version, OccurredAt: at, ThreadKey: ext,
		Actors: []string{"@ines"}, Subject: subject, Body: subject}
}

// An older version of an event delivered after a newer one never
// wins: the newest time stays current and the late value lands in history.
func TestStepAnOlderVersionDeliveredLateLandsInHistoryOnly(t *testing.T) {
	g := newRig(t)
	g.model.answers["sync at 10:00"] = boardJSON("Thu 26 Nov 10:00 AM", "2026-11-26T11:00:00-05:00", false)
	g.model.answers["sync at 11:30"] = boardJSON("Thu 26 Nov 11:30 AM", "2026-11-26T12:30:00-05:00", true)
	g.model.answers["sync at 10:30"] = boardJSON("Thu 26 Nov 10:30 AM", "2026-11-26T11:30:00-05:00", true)

	g.src.push(event("ev-board", "1", "Board prep sync at 10:00", g.now))
	g.step()
	g.now = g.now.Add(2 * time.Hour)
	g.src.push(event("ev-board", "3", "Board prep sync at 11:30", g.now))
	g.step()
	g.now = g.now.Add(90 * time.Minute)
	g.src.push(event("ev-board", "2", "Board prep sync at 10:30", g.now)) // v2, delivered last
	g.step()

	ts := g.openThreads()
	if len(ts) != 1 {
		t.Fatalf("threads = %d, want 1", len(ts))
	}
	if f, ok := ts[0].CurrentFact("start_at"); !ok || f.Value != "Thu 26 Nov 11:30 AM" {
		t.Fatalf("current start_at = %q, want the newest version's 11:30 AM", f.Value)
	}
	hist, err := g.st.FactHistory(context.Background(), ab.ScopePersonal, ts[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	late := false
	for _, f := range hist {
		if f.Value == "Thu 26 Nov 10:30 AM" {
			late = !f.Current()
		}
	}
	if !late {
		t.Fatalf("the late 10:30 AM is not in history: %+v", hist)
	}
}
