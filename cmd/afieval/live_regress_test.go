package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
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
//     finds the case it acts on, whatever the model keyed it;
//   - the sales week: needs you comes from typed evidence only, so a step
//     of yours the model left undated ("sign the NDA", "join the sync") or
//     its needs_you with nothing behind it never fills Needs you;
//   - the traveler's receipts: a charge with its amount that asks nothing is
//     filed, though the mail never names the card;
//   - the assistant's week: a question on news ("booking confirmed, anything
//     to do?") sent with needs_you false opens no Ask.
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
	t.Run("sales-typed-needs.jsonl", func(t *testing.T) {
		s := eval.Decisions(replay(t, "sales-typed-needs.jsonl"))
		for _, cp := range s.Checkpoints {
			for _, k := range cp.Extra {
				switch k {
				case "sign:nda-3", "sign:data-processing-addendum-2", "mtg:planning-sync-5":
					t.Errorf("%s: %s in Needs you with no Ask, dated step or deadline today", cp.Name, k)
				}
			}
		}
	})
	t.Run("traveler-receipts.jsonl", func(t *testing.T) {
		s := eval.Decisions(replay(t, "traveler-receipts.jsonl"))
		for _, cp := range s.Checkpoints {
			for _, m := range cp.StateMiss {
				if strings.HasPrefix(m, "expense:uber-2 ") {
					t.Errorf("%s: %s; a receipt that asks nothing is filed", cp.Name, m)
				}
			}
		}
	})
	t.Run("ea-news-question.jsonl", func(t *testing.T) {
		s := eval.Decisions(replay(t, "ea-news-question.jsonl"))
		for _, cp := range s.Checkpoints {
			if cp.Name == "d01 morning" && slices.Contains(cp.Extra, "trip:s-o-paulo-2") {
				t.Errorf("%s: a confirmed booking's question put the trip in Needs you", cp.Name)
			}
		}
	})
}
