package eval

import (
	"math"
	"strings"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

func TestNeedsYouPrecisionAndRecallPerCheckpointAndMicroAveraged(t *testing.T) {
	r := cleanRun(t)
	// "after" wants [invoice]; Afi shows the invoice and the trip in Needs you.
	r.Checkpoints[1].Today.NeedsYou = append(r.Checkpoints[1].Today.NeedsYou, row("t1", ab.T("Trip")))
	s := Decisions(r)
	if len(s.Checkpoints) != 2 {
		t.Fatalf("want 2 scored checkpoints, got %d", len(s.Checkpoints))
	}
	after := s.Checkpoints[1]
	if !near(after.Precision, 0.5) || !near(after.Recall, 1) || strings.Join(after.Extra, ",") != "trip" {
		t.Fatalf("after: %+v", after)
	}
	// micro: TP 2 over 3 shown, 2 wanted.
	if !near(s.NeedsYouPrecision, 2.0/3) || !near(s.NeedsYouRecall, 1) {
		t.Fatalf("micro P %.3f R %.3f", s.NeedsYouPrecision, s.NeedsYouRecall)
	}
	// A missed thread lowers recall and is named.
	r.Checkpoints[0].Today.NeedsYou = nil
	s = Decisions(r)
	if !near(s.Checkpoints[0].Recall, 0) || strings.Join(s.Checkpoints[0].Missed, ",") != "trip" || !near(s.NeedsYouRecall, 0.5) {
		t.Fatalf("missed: %+v micro R %.3f", s.Checkpoints[0], s.NeedsYouRecall)
	}
}

func TestPairwiseClusteringF1(t *testing.T) {
	r := cleanRun(t)
	// trip split (rebook in its own thread t3), noise merged into the invoice.
	r.SignalThread = map[string]string{"m-book": "t1", "m-cancel": "t1", "m-rebook": "t3", "m-inv": "t2", "m-noise": "t2"}
	s := Decisions(r)
	// true pairs: book-cancel, book-rebook, cancel-rebook; predicted: book-cancel, inv-noise.
	if !near(s.ClusterPrecision, 0.5) || !near(s.ClusterRecall, 1.0/3) || !near(s.ClusterF1, 0.4) {
		t.Fatalf("P %.3f R %.3f F1 %.3f", s.ClusterPrecision, s.ClusterRecall, s.ClusterF1)
	}
	if s := Decisions(cleanRun(t)); !near(s.ClusterF1, 1) {
		t.Fatalf("clean F1 %.3f", s.ClusterF1)
	}
}

func TestPingPrecisionStateChannelsAndTimeToSurface(t *testing.T) {
	r := cleanRun(t)
	r.SignalStep = map[string]int{"m-cancel": 4}
	r.Pings[0].Step = 4
	r.Pings = append(r.Pings, Ping{At: ts("2026-11-29T15:01:00-05:00"), SignalID: "m-inv", Step: 9})
	s := Decisions(r)
	if !near(s.PingPrecision, 0.5) {
		t.Fatalf("ping precision %.3f", s.PingPrecision)
	}
	if s.TimeToSurface["m-cancel"] != 0 || s.TTSMax != 0 {
		t.Fatalf("tts %v max %d", s.TimeToSurface, s.TTSMax)
	}
	if !near(s.StateAccuracy, 1) {
		t.Fatalf("state %.3f %v", s.StateAccuracy, s.Checkpoints[1].StateMiss)
	}
	snap := r.Checkpoints[1].Threads["t1"]
	snap.Slots = map[string]string{"outbound": "AC 7xx 2:57 PM"}
	r.Checkpoints[1].Threads["t1"] = snap
	r.Checkpoints[1].Channels = []wire.ChannelRow{{Name: "travel"}}
	s = Decisions(r)
	if s.StateAccuracy >= 1 || len(s.Checkpoints[1].StateMiss) != 1 {
		t.Fatalf("a wrong slot lowers state accuracy: %.3f %v", s.StateAccuracy, s.Checkpoints[1].StateMiss)
	}
	if !near(s.ChannelAccuracy, 0.5) || strings.Join(s.Invented, ",") != "travel" {
		t.Fatalf("invented #travel: %.3f %v", s.ChannelAccuracy, s.Invented)
	}
}

func TestMustNotShowAndCalm(t *testing.T) {
	r := cleanRun(t)
	r.SignalThread["m-noise"] = "noise"
	r.ThreadIDs["noise"] = "t9"
	r.Checkpoints[0].Today.Moving = []wire.ThreadRow{row("t9", ab.T("Sale"))}
	s := Decisions(r)
	if s.MustNotShow != 1 || strings.Join(s.Checkpoints[0].Shown, ",") != "signal:m-noise" {
		t.Fatalf("the noise thread was shown: %d %v", s.MustNotShow, s.Checkpoints[0].Shown)
	}
	r.Scenario.Oracles[1].Quiet = true // wants 2 rows; 3 are allowed
	if s := Decisions(r); !near(s.Calm, 1) {
		t.Fatalf("2 rows is calm: %.3f", s.Calm)
	}
	r.Checkpoints[1].Today.Moving = append(r.Checkpoints[1].Today.Moving, row("t5", ab.T("a")), row("t6", ab.T("b")))
	if s := Decisions(r); !near(s.Calm, 0) {
		t.Fatalf("4 rows on a quiet moment is not calm: %.3f", s.Calm)
	}
}

func TestGateThresholds(t *testing.T) {
	ok := Scores{NeedsYouPrecision: 0.85, NeedsYouRecall: 0.9, StillOpenRecall: 0.9, PingPrecision: 0.9, ClusterF1: 0.9, StateAccuracy: 0.9,
		DotAccuracy: 1, ChannelAccuracy: 1, PlacementAccuracy: 0.85, Calm: 1, TimeToSurface: map[string]int{"a": 1}, TTSMax: 1,
		Traits: map[string]bool{"recall": true}}
	if pass, why := Gate(ok, nil); !pass {
		t.Fatalf("at the thresholds the gate passes: %v", why)
	}
	cases := map[string]func(*Scores){
		"needs-you precision": func(s *Scores) { s.NeedsYouPrecision = 0.84 },
		"needs-you recall":    func(s *Scores) { s.NeedsYouRecall = 0.89 },
		"still-open recall":   func(s *Scores) { s.StillOpenRecall = 0.89 },
		"ping precision":      func(s *Scores) { s.PingPrecision = 0.89 },
		"clustering F1":       func(s *Scores) { s.ClusterF1 = 0.89 },
		"state accuracy":      func(s *Scores) { s.StateAccuracy = 0.89 },
		"channels":            func(s *Scores) { s.Invented = []string{"stuff"} },
		"placement":           func(s *Scores) { s.PlacementAccuracy = 0.84 },
		"time-to-surface":     func(s *Scores) { s.TTSMax = 2 },
		"calm":                func(s *Scores) { s.Calm = 0.5 },
		"must-not-show":       func(s *Scores) { s.MustNotShow = 1 },
		"trait recall":        func(s *Scores) { s.Traits = map[string]bool{"recall": false} },
		"unscored oracle":     func(s *Scores) { s.Unscored = []string{"day 3"} },
		"tone vs terse":       func(s *Scores) { s.WinTerse = ptr(0.69) },
		"magic vs baseline":   func(s *Scores) { s.WinBaseline = ptr(0.79) },
	}
	for name, breakIt := range cases {
		s := ok
		breakIt(&s)
		if pass, why := Gate(s, nil); pass || !strings.Contains(strings.Join(why, ";"), name) {
			t.Errorf("%s: pass=%v why=%v", name, pass, why)
		}
	}
	if pass, why := Gate(ok, []Violation{{Rule: RuleNag, Msg: "x"}}); pass || !strings.Contains(why[0], "invariant") {
		t.Fatalf("any invariant fails the gate: %v", why)
	}
	s := ok
	s.WinTerse, s.WinVerbose, s.WinBaseline = ptr(0.7), ptr(0.7), ptr(0.8)
	if pass, why := Gate(s, nil); !pass {
		t.Fatalf("judge rates at the thresholds pass: %v", why)
	}
}

func ptr(f float64) *float64 { return &f }

// brainRun is a run over brain-like.jsonl that passes every trait.
func brainRun(t *testing.T) Run {
	t.Helper()
	sc, err := LoadScenario("testdata/scenarios/brain-like.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	cp := func(name string) Checkpoint {
		for _, o := range sc.Oracles {
			if o.Name == name {
				return Checkpoint{Name: name, At: o.At}
			}
		}
		t.Fatalf("no oracle %q", name)
		return Checkpoint{}
	}
	home := func(seq int64, at, thread, lead string) wire.HomeItem {
		return wire.HomeItem{Seq: seq, At: ts(at), Type: wire.HomeThreadRow, Author: "afi", ThreadID: thread, LeadIn: lead}
	}
	brief := func(seq int64, at, text string) wire.HomeItem {
		return wire.HomeItem{Seq: seq, At: ts(at), Type: wire.HomeRundown, Author: "afi", Text: text}
	}
	r := Run{Scenario: sc,
		SignalThread: map[string]string{"m-deck-promise": "deck", "m-nadia-chase": "deck", "m-trip-lisbon": "trip", "ev-offsite": "trip",
			"ev-halvorsen": "prep", "m-halvorsen-redlines": "prep", "m-offer-pixel": "pixel", "m-digest-1": "d41", "m-digest-2": "d42",
			"m-digest-3": "d43", "ev-design-review": "review"},
	}
	cps := []Checkpoint{cp("forgetting: the offer is gone after day 2"), cp("change: said once, then only 4:00 PM"),
		cp("association: the offsite joins the trip"), cp("recall: the deck promised on day 1"),
		cp("learning: the third digest is quiet"), cp("anticipation: prep before the 10:00")}
	cps[0].Home = []wire.HomeItem{home(1, "2026-11-30T09:05:00-05:00", "pixel", "PixelForge's annual offer ends tomorrow; I'd stay monthly."),
		home(2, "2026-12-02T15:05:00-05:00", "review", "Changed: the design review moved from 2:00 PM to 4:00 PM.")}
	cps[1].Home = []wire.HomeItem{brief(3, "2026-12-03T08:00:00-05:00", "Design review is now at 4:00 PM in Studio B.")}
	cps[2].Home = []wire.HomeItem{home(4, "2026-12-03T11:05:00-05:00", "trip", "Your planning offsite on Thu 10 Dec clashes with Lisbon. Join remotely?")}
	cps[3].Home = []wire.HomeItem{home(5, "2026-12-14T09:12:00-05:00", "deck", "Nadia is asking for the Q1 deck you promised for Fri 4 Dec. Send it today?")}
	cps[5].Home = []wire.HomeItem{home(6, "2026-12-15T16:02:00-05:00", "prep", "Halvorsen sent redlines to review before Wednesday's 10:00 AM.")}
	r.Checkpoints = cps
	return r
}

func TestBrainTraitsPassOnAGoodRun(t *testing.T) {
	got := BrainTraits(brainRun(t))
	for _, name := range []string{TraitRecall, TraitAssociation, TraitAnticipation, TraitForgetting, TraitLearning, TraitChange} {
		if !got[name] {
			t.Errorf("%s should pass: %v", name, got)
		}
	}
}

func TestBrainTraitsFailWhenTheBrainForgetsOrNags(t *testing.T) {
	cases := map[string]func(*Run){
		TraitRecall: func(r *Run) { // the update never names the due date
			r.Checkpoints[3].Home[0].LeadIn = "Nadia is asking about the Q1 deck."
		},
		TraitAssociation: func(r *Run) { r.SignalThread["ev-offsite"] = "offsite" },
		TraitAnticipation: func(r *Run) { // first mentioned after the meeting began
			r.Checkpoints[5].Home[0].At = ts("2026-12-16T10:05:00-05:00")
		},
		TraitForgetting: func(r *Run) {
			r.Checkpoints[1].Home = append(r.Checkpoints[1].Home, brief(7, "2026-12-03T08:01:00-05:00", "PixelForge's offer ended."))
		},
		TraitLearning: func(r *Run) {
			r.Checkpoints[4].Today.Moving = []wire.ThreadRow{row("d43", ab.T("Digest"))}
		},
		TraitChange: func(r *Run) { // says the old time again
			r.Checkpoints[1].Home = append(r.Checkpoints[1].Home, brief(8, "2026-12-03T08:02:00-05:00", "Design review moved from 2:00 PM to 4:00 PM, as I said."))
		},
	}
	for name, breakIt := range cases {
		r := brainRun(t)
		breakIt(&r)
		if got := BrainTraits(r); got[name] {
			t.Errorf("%s should fail: %v", name, got)
		}
	}
}

func brief(seq int64, at, text string) wire.HomeItem {
	return wire.HomeItem{Seq: seq, At: ts(at), Type: wire.HomeRundown, Author: "afi", Text: text}
}

// Still open is scored on its own: an aged Ask the oracle puts in Still open
// must be folded there, not shown in Needs you or missing.
func TestStillOpenRecallIsScoredSeparately(t *testing.T) {
	r := cleanRun(t)
	r.Scenario.Oracles[1].StillOpen = []string{"trip"}
	s := Decisions(r)
	if !near(s.StillOpenRecall, 0) || strings.Join(s.Checkpoints[1].StillOpenMissed, ",") != "trip" {
		t.Fatalf("an aged Ask not in Still open: recall %.2f missed %v", s.StillOpenRecall, s.Checkpoints[1].StillOpenMissed)
	}
	if ok, why := Gate(s, nil); ok || !strings.Contains(strings.Join(why, ";"), "still-open recall") {
		t.Fatalf("gate passed a missed Still open row: %v", why)
	}
	r.Checkpoints[1].Today.StillOpen = []wire.ThreadRow{row("t1", ab.T("Trip"))}
	if s = Decisions(r); !near(s.StillOpenRecall, 1) {
		t.Fatalf("Still open shown: recall %.2f", s.StillOpenRecall)
	}
	if s := Decisions(cleanRun(t)); !near(s.StillOpenRecall, 1) {
		t.Fatalf("no Still open wanted: recall %.2f, want 1", s.StillOpenRecall)
	}
}

// A change on another thread to the same time is that thread's change: it
// neither repeats this thread's announcement nor says its old value.
func TestTheChangeTraitReadsOnlyItsOwnThread(t *testing.T) {
	r := brainRun(t)
	r.Checkpoints[1].Home = append(r.Checkpoints[1].Home,
		home(9, "2026-12-03T09:00:00-05:00", "deck", "Changed: the vendor call moved from 2:00 PM to 4:00 PM."))
	if got := BrainTraits(r); !got[TraitChange] {
		t.Fatalf("another thread's change counted against this one: %v", got)
	}
}

func home(seq int64, at, thread, lead string) wire.HomeItem {
	return wire.HomeItem{Seq: seq, At: ts(at), Type: wire.HomeThreadRow, Author: "afi", ThreadID: thread, LeadIn: lead}
}

// When the slot changes again, the first change is over: the next change
// line names its value as the from side and that is not a second announcement.
func TestTheChangeTraitEndsWhenTheSlotChangesAgain(t *testing.T) {
	r := brainRun(t)
	r.Checkpoints[1].Home = append(r.Checkpoints[1].Home,
		home(9, "2026-12-03T09:00:00-05:00", "review", "Changed: the design review moved from 4:00 PM to 5:30 PM."))
	if got := BrainTraits(r); got[TraitChange] {
		t.Fatalf("without an end, a later change line re-announces 4:00 PM: %v", got)
	}
	for i := range r.Scenario.Oracles {
		if tr := r.Scenario.Oracles[i].Trait; tr != nil && tr.Name == TraitChange {
			until := ts("2026-12-03T09:00:00-05:00")
			tr.Until = &until
		}
	}
	if got := BrainTraits(r); !got[TraitChange] {
		t.Fatalf("the change after the slot changed again is the next change: %v", got)
	}
}
