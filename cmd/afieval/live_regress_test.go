package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
)

// Live answers pinned: each file under testdata/live is a scenario with a
// live model's own answers in place of the recorded ones (the export of a
// -live-triage run), replayed offline. Each pins a failure the live loop
// fixed with a general rule:
//   - the quiet-hours files: a critical cancellation before the person's
//     quiet hours end, with a rebooking after them, waits (the person's own
//     quiet hours, and quiet hours that break only when waiting is too late);
//   - the Dot week: the cancellation pings once and every scripted act
//     finds the case it acts on, whatever the model keyed it.
func TestLiveAnswersKeepTheirFixes(t *testing.T) {
	rates := triage.Rates{Model: "vendor/model-a", InPerM: 0.05, OutPerM: 0.5}
	replay := func(t *testing.T, name string) eval.Run {
		t.Helper()
		path := filepath.Join("testdata", "live", name)
		sc, err := eval.LoadScenario(path)
		if err != nil {
			t.Fatal(err)
		}
		r, err := replayRun(context.Background(), sc, RunOptions{Path: path, Rates: rates})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, name := range []string{"traveler-quiet-hours.jsonl", "ea-quiet-hours.jsonl"} {
		t.Run(name, func(t *testing.T) {
			for _, v := range eval.Invariants(replay(t, name)) {
				if v.Rule == eval.RuleQuietPing {
					t.Errorf("%s", v)
				}
			}
		})
	}
	t.Run("dot-week-cancel.jsonl", func(t *testing.T) {
		r := replay(t, "dot-week-cancel.jsonl")
		if len(r.Pings) != 1 || r.Pings[0].SignalID != "m-ac-cancel" {
			t.Errorf("pings %+v, want the cancellation once", r.Pings)
		}
		if len(r.Unplayed) != 0 {
			t.Errorf("unplayed acts %v", r.Unplayed)
		}
	})
}
