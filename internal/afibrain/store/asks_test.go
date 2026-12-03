package store

import (
	"context"
	"errors"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func TestAskOpensAnswersAndRecomputesState(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	dl := now.Add(48 * time.Hour)
	ask, err := s.OpenAsk(ctx, ab.ScopePersonal, tp.Rev, Ask{TopicID: tp.ID, Question: "Business or personal?", Options: []string{"Business", "Personal"}, Recommended: "Business", DeadlineAt: &dl})
	if err != nil || ask.ID == "" || !ask.OpenedAt.Equal(*now) || ask.Scope != ab.ScopePersonal {
		t.Fatalf("open ask %+v %v", ask, err)
	}
	got, _ := s.GetTopic(ctx, ab.ScopePersonal, tp.ID)
	if got.State != ab.StateWaitingYou || got.NeedsYou != 1 || len(got.Asks) != 1 {
		t.Fatalf("topic after ask %+v", got)
	}
	if _, err := s.OpenAsk(ctx, ab.ScopePersonal, tp.Rev, Ask{TopicID: tp.ID, Question: "again"}); !errors.Is(err, ErrStale) {
		t.Fatalf("stale ask: %v", err)
	}
	if open, _ := s.OpenAsks(ctx, ab.OrgScope("acme")); len(open) != 0 {
		t.Fatalf("org sees personal asks: %+v", open)
	}
	if _, err := s.AnswerAsk(ctx, ab.OrgScope("acme"), ask.ID, "Business"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross scope answer: %v", err)
	}
	if err := s.RecordShown(ctx, ab.ScopePersonal, ask.ID); err != nil {
		t.Fatal(err)
	}
	ans, err := s.AnswerAsk(ctx, ab.ScopePersonal, ask.ID, "Business")
	if err != nil || ans.AnsweredAt == nil || ans.ClosedAt == nil || ans.Answer != "Business" || ans.ShownCount != 1 {
		t.Fatalf("answer %+v %v", ans, err)
	}
	if _, err := s.AnswerAsk(ctx, ab.ScopePersonal, ask.ID, "Personal"); !errors.Is(err, ErrStale) {
		t.Fatalf("double answer: %v", err)
	}
	got, _ = s.GetTopic(ctx, ab.ScopePersonal, tp.ID)
	if got.State != ab.StateActive || got.NeedsYou != 0 {
		t.Fatalf("topic after answer %s needsYou %d", got.State, got.NeedsYou)
	}
	if open, _ := s.OpenAsks(ctx, ab.ScopePersonal); len(open) != 0 {
		t.Fatalf("answered ask still open %+v", open)
	}
}

func TestClosingATopicClosesItsAsksSilently(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	ask, err := s.OpenAsk(ctx, ab.ScopePersonal, tp.Rev, Ask{TopicID: tp.ID, Question: "Rebook?"})
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := s.GetTopic(ctx, ab.ScopePersonal, tp.ID)
	if _, err := s.UpdateTopic(ctx, ab.ScopePersonal, tp.ID, cur.Rev, func(x *ab.Topic) error { x.State = ab.StateExpired; return nil }); err != nil {
		t.Fatal(err)
	}
	asks, _ := s.AsksOf(ctx, ab.ScopePersonal, tp.ID)
	if len(asks) != 1 || asks[0].ID != ask.ID || asks[0].ClosedAt == nil || asks[0].AnsweredAt != nil {
		t.Fatalf("ask not closed with its topic %+v", asks)
	}
	if _, err := s.AnswerAsk(ctx, ab.ScopePersonal, ask.ID, "yes"); !errors.Is(err, ErrStale) {
		t.Fatalf("answered an expired ask: %v", err)
	}
}

func TestAskResurfacesAndAgesOnce(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	ask, _ := s.OpenAsk(ctx, ab.ScopePersonal, tp.Rev, Ask{TopicID: tp.ID, Question: "Rebook?"})
	if err := s.RecordResurfaced(ctx, ab.ScopePersonal, ask.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordResurfaced(ctx, ab.ScopePersonal, ask.ID); err == nil {
		t.Fatal("resurfaced twice")
	}
	if fresh, err := s.MarkAged(ctx, ab.ScopePersonal, ask.ID); err != nil || !fresh {
		t.Fatalf("first age %v %v", fresh, err)
	}
	if fresh, _ := s.MarkAged(ctx, ab.ScopePersonal, ask.ID); fresh {
		t.Fatal("aged twice")
	}
	got, _ := s.GetAsk(ctx, ab.ScopePersonal, ask.ID)
	if got.ResurfacedAt == nil || got.AgedAt == nil {
		t.Fatalf("ask %+v", got)
	}
}

func TestDeriveState(t *testing.T) {
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)
	cases := []struct {
		name     string
		needsYou bool
		next     ab.Next
		want     ab.TopicState
	}{
		{"open ask", true, ab.Next{}, ab.StateWaitingYou},
		{"next step is mine, due today", false, ab.Next{Owner: ab.OwnerMe, DueAt: &later}, ab.StateWaitingYou},
		{"next step is mine, undated", false, ab.Next{Owner: ab.OwnerMe}, ab.StateActive},
		{"someone else owes", false, ab.Next{Owner: "@dana"}, ab.StateWaitingOthers},
		{"later and nobody owes", false, ab.Next{Owner: ab.OwnerAfi, DueAt: &later}, ab.StateScheduled},
		{"nothing pending", false, ab.Next{}, ab.StateActive},
		{"due passed", false, ab.Next{DueAt: &now}, ab.StateActive},
	}
	for _, c := range cases {
		if got := DeriveState(ab.KindGeneric, c.needsYou, c.next, now); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestAnAskKeepsTheAnswersThatCloseItsCase(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX8")
	ask, err := s.OpenAsk(ctx, ab.ScopePersonal, tp.Rev, Ask{TopicID: tp.ID, Question: "Expense the ride?",
		Options: []string{"Expense it", "Personal"}, ClosesOn: []string{"Expense it"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAsk(ctx, ab.ScopePersonal, ask.ID)
	if err != nil || len(got.ClosesOn) != 1 || got.ClosesOn[0] != "Expense it" {
		t.Fatalf("closes on %v %v", got.ClosesOn, err)
	}
}
