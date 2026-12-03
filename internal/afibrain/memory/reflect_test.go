package memory

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// The nightly reflection lists tomorrow's promises, marks overdue open ones
// broken, finds an action repeated 3 times in 4 weeks, and retires inferred
// facts whose confidence decayed away.
func TestReflect(t *testing.T) {
	st, clock := openStore(t, t0.Add(-40*24*time.Hour))

	// Facts: an inferred fact last confirmed 40 days ago at 0.42 decays below 0.4;
	// a user fact of the same age never does.
	gone, _ := st.AddFact(bg, me, store.MemoryInput{Subject: "@raj", Predicate: "team", Value: "growth", Confidence: 0.42, Origin: afibrain.OriginInferred})
	kept, _ := st.AddFact(bg, me, store.MemoryInput{Subject: "@raj", Predicate: "org", Value: "Acme", Origin: afibrain.OriginUser})

	// A policy recorded 3 times, but spread over 40 days: no pattern.
	slow := store.Policy{ActionType: "archive_newsletter", Match: map[string]string{"sender": "news.example"}, Effect: store.EffectAct, Origin: store.PolicyAnswer}
	for _, back := range []int{40, 30, 1} {
		*clock = t0.Add(-time.Duration(back) * 24 * time.Hour)
		if _, err := st.RecordPolicy(bg, me, slow); err != nil {
			t.Fatal(err)
		}
	}
	// One recorded 3 times this fortnight: a pattern.
	fast := store.Policy{ActionType: "file_receipt", Match: map[string]string{"sender": "stripe.com"}, Effect: store.EffectAct, Origin: store.PolicyAnswer}
	for _, back := range []int{14, 7, 2} {
		*clock = t0.Add(-time.Duration(back) * 24 * time.Hour)
		if _, err := st.RecordPolicy(bg, me, fast); err != nil {
			t.Fatal(err)
		}
	}

	*clock = t0
	tomorrow := t0.Add(24 * time.Hour)
	yesterday := t0.Add(-24 * time.Hour)
	later := t0.Add(72 * time.Hour)
	due, _ := st.AddCommitment(bg, me, store.CommitmentInput{By: "me", To: "@raj", What: "pricing spec", DueAt: &tomorrow})
	late, _ := st.AddCommitment(bg, me, store.CommitmentInput{By: "@raj", To: "me", What: "contract", DueAt: &yesterday})
	_, _ = st.AddCommitment(bg, me, store.CommitmentInput{By: "me", To: "@dana", What: "deck", DueAt: &later})

	r, err := Reflect(bg, st, me, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.DueTomorrow) != 1 || r.DueTomorrow[0].ID != due.ID {
		t.Fatalf("due tomorrow %+v", r.DueTomorrow)
	}
	if len(r.Broken) != 1 || r.Broken[0].ID != late.ID || r.Broken[0].Status != store.CommitmentBroken {
		t.Fatalf("broken %+v", r.Broken)
	}
	if open, _ := st.OpenCommitments(bg, me, store.CommitmentFilter{}); len(open) != 2 {
		t.Fatalf("open after reflect %d", len(open))
	}
	if len(r.Patterns) != 1 || r.Patterns[0].ActionType != "file_receipt" || r.Patterns[0].Times != 3 {
		t.Fatalf("patterns %+v", r.Patterns)
	}
	if s := r.Patterns[0].Suggestion; !strings.Contains(s, "file receipt") || !strings.Contains(s, "stripe.com") {
		t.Fatalf("suggestion %q", s)
	}
	if r.Retired != 1 {
		t.Fatalf("retired %d", r.Retired)
	}
	if f, _ := st.FactByID(bg, me, gone.ID); f.Current() {
		t.Fatal("decayed fact still current")
	}
	if f, _ := st.FactByID(bg, me, kept.ID); !f.Current() {
		t.Fatal("user fact retired")
	}

	// A second run the same night finds nothing new to break or retire.
	again, err := Reflect(bg, st, me, t0)
	if err != nil || len(again.Broken) != 0 || again.Retired != 0 {
		t.Fatalf("second reflect %+v, %v", again, err)
	}
}

func TestFindPatternsIsPure(t *testing.T) {
	ago := func(days int) time.Time { return t0.Add(-time.Duration(days) * 24 * time.Hour) }
	pols := []store.Policy{
		{ActionType: "skip_promo", Effect: store.EffectSuppress, Match: map[string]string{"kind": "promo"}, SeenAt: []time.Time{ago(27), ago(10), ago(1), ago(0)}},
		{ActionType: "send_reply", Effect: store.EffectAct, SeenAt: []time.Time{ago(29), ago(10), ago(1)}},
	}
	got := FindPatterns(pols, t0)
	if len(got) != 1 || got[0].ActionType != "skip_promo" || got[0].Times != 4 || !strings.HasPrefix(got[0].Suggestion, "Never skip promo") {
		t.Fatalf("patterns %+v", got)
	}
}
