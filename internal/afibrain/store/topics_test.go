package store

import (
	"context"
	"errors"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	_ "github.com/Agent-Field/codeaf/internal/afibrain/kinds"
)

// clockTest opens a brain whose clock the test moves by hand.
func clockTest(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	s := openTest(t)
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })
	return s, &now
}

func newTrip(t *testing.T, s *Store, scope ab.Scope, key string) ab.Topic {
	t.Helper()
	tp, err := s.CreateTopic(context.Background(), ab.Topic{Scope: scope, Kind: ab.KindTravel, Key: key, Title: "Boston trip"})
	if err != nil {
		t.Fatal(err)
	}
	return tp
}

func TestCreateAndGetTopicStaysInItsScope(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	if tp.ID == "" || tp.Rev != 1 || tp.State != ab.StateActive || tp.Class != ab.ClassCase {
		t.Fatalf("created %+v", tp)
	}
	got, err := s.GetTopic(ctx, ab.ScopePersonal, tp.ID)
	if err != nil || got.Title != "Boston trip" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := s.GetTopic(ctx, ab.OrgScope("acme"), tp.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other scope read: %v, want ErrNotFound", err)
	}
	if _, err := s.FindOpenByKey(ctx, ab.OrgScope("acme"), "booking:QX7"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other scope key: %v", err)
	}
	if f, err := s.FindOpenByKey(ctx, ab.ScopePersonal, "booking:QX7"); err != nil || f.ID != tp.ID {
		t.Fatalf("find by key: %+v %v", f, err)
	}
	if _, err := s.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindTravel, Key: "booking:QX7", Title: "dup"}); err == nil {
		t.Fatal("two open topics with one key")
	}
}

func TestUpdateTopicRefusesStaleRevAndOtherScope(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	up, err := s.UpdateTopic(ctx, ab.ScopePersonal, tp.ID, tp.Rev, func(x *ab.Topic) error { x.Title = "Boston return"; return nil })
	if err != nil || up.Rev != tp.Rev+1 || up.Title != "Boston return" {
		t.Fatalf("update: %+v %v", up, err)
	}
	if _, err := s.UpdateTopic(ctx, ab.ScopePersonal, tp.ID, tp.Rev, func(x *ab.Topic) error { x.Title = "x"; return nil }); !errors.Is(err, ErrStale) {
		t.Fatalf("stale rev: %v", err)
	}
	if _, err := s.UpdateTopic(ctx, ab.OrgScope("acme"), tp.ID, up.Rev, func(x *ab.Topic) error { x.Title = "x"; return nil }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross scope: %v", err)
	}
	if _, err := s.UpdateTopic(ctx, ab.ScopePersonal, tp.ID, up.Rev, func(x *ab.Topic) error { x.Scope = ab.OrgScope("acme"); return nil }); err == nil {
		t.Fatal("scope changed by update")
	}
}

func TestUpdateTopicStateGoesThroughTransition(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	res, err := s.UpdateTopic(ctx, ab.ScopePersonal, tp.ID, tp.Rev, func(x *ab.Topic) error { x.State = ab.StateResolved; return nil })
	if err != nil || res.ClosedAt == nil || !res.ClosedAt.Equal(*now) || res.ArchivedAt != nil {
		t.Fatalf("resolve: %+v %v", res, err)
	}
	if _, err := s.UpdateTopic(ctx, ab.ScopePersonal, tp.ID, res.Rev, func(x *ab.Topic) error { x.State = ab.StateActive; return nil }); err == nil {
		t.Fatal("resolved reopened without a contradicting signal")
	}
	re, err := s.ReopenTopic(ctx, ab.ScopePersonal, tp.ID, res.Rev, ab.StateActive, "sig_again")
	if err != nil || re.State != ab.StateActive || re.ClosedAt != nil {
		t.Fatalf("reopen: %+v %v", re, err)
	}
	ex, err := s.UpdateTopic(ctx, ab.ScopePersonal, tp.ID, re.Rev, func(x *ab.Topic) error { x.State = ab.StateExpired; return nil })
	if err != nil || ex.ArchivedAt == nil {
		t.Fatalf("expired must archive at once: %+v %v", ex, err)
	}
	evs, err := s.Events(ctx, ab.ScopePersonal, tp.ID)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range evs {
		kinds = append(kinds, e.Kind)
	}
	want := []string{ab.EventCreated, ab.EventState, ab.EventState, ab.EventExpired}
	if len(kinds) != len(want) {
		t.Fatalf("events %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("events %v, want %v", kinds, want)
		}
	}
}

func TestSetFactSupersedesInPlace(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	r1, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, tp.Rev, FactInput{Slot: "return", Value: "AC342", Signal: "sig_1"})
	if err != nil || !r1.Changed || r1.Superseded != nil {
		t.Fatalf("first fact: %+v %v", r1, err)
	}
	same, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, r1.Rev, FactInput{Slot: "return", Value: "AC342"})
	if err != nil || same.Changed || same.Rev != r1.Rev {
		t.Fatalf("same value must be a no-op: %+v %v", same, err)
	}
	*now = now.Add(time.Hour)
	r2, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, r1.Rev, FactInput{Slot: "return", Value: "UA902", Signal: "sig_2"})
	if err != nil || !r2.Changed || r2.Superseded == nil || r2.Superseded.Value != "AC342" {
		t.Fatalf("supersede: %+v %v", r2, err)
	}
	if r2.Superseded.InvalidAt == nil || r2.Superseded.SupersededBy != r2.Fact.ID {
		t.Fatalf("old fact not retired: %+v", r2.Superseded)
	}
	got, _ := s.GetTopic(ctx, ab.ScopePersonal, tp.ID)
	if f, ok := got.CurrentFact("return"); !ok || f.Value != "UA902" || len(got.Facts) != 1 || got.FactRev != 2 {
		t.Fatalf("current facts %+v factRev %d", got.Facts, got.FactRev)
	}
	hist, _ := s.FactHistory(ctx, ab.ScopePersonal, tp.ID)
	if len(hist) != 2 || hist[0].Value != "AC342" || hist[0].Current() || hist[1].Value != "UA902" {
		t.Fatalf("history %+v", hist)
	}
	if _, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, r2.Rev, FactInput{Slot: "price", Value: "x"}); err == nil {
		t.Fatal("slot outside the kind accepted")
	}
	if _, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, r1.Rev, FactInput{Slot: "return", Value: "DL1"}); !errors.Is(err, ErrStale) {
		t.Fatalf("stale fact write: %v", err)
	}
	if _, err := s.SetFact(ctx, ab.OrgScope("acme"), tp.ID, r2.Rev, FactInput{Slot: "return", Value: "DL1"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross scope fact: %v", err)
	}
	evs, _ := s.Events(ctx, ab.ScopePersonal, tp.ID)
	last := evs[len(evs)-2:]
	if last[0].Kind != ab.EventSuperseded || last[0].From != "AC342" || last[0].To != "UA902" || last[1].Kind != ab.EventFactSet {
		t.Fatalf("events %+v", last)
	}
}

func TestUserFactWinsOverInferredUnlessNewer(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	from := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	u, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, tp.Rev, FactInput{Slot: "return", Value: "UA902", Origin: ab.OriginUser, ValidFrom: &from})
	if err != nil {
		t.Fatal(err)
	}
	kept, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, u.Rev, FactInput{Slot: "return", Value: "AC342", Origin: ab.OriginInferred, ValidFrom: &from})
	if err != nil || kept.Changed || !kept.KeptUser || kept.Fact.Value != "UA902" {
		t.Fatalf("inferred overrode the person's value: %+v %v", kept, err)
	}
	later := from.Add(24 * time.Hour)
	nw, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, u.Rev, FactInput{Slot: "return", Value: "DL40", Origin: ab.OriginInferred, ValidFrom: &later})
	if err != nil || !nw.Changed || nw.Fact.Value != "DL40" {
		t.Fatalf("a later-valid inferred fact must supersede: %+v %v", nw, err)
	}
}

func TestListTopicsFilters(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	a := newTrip(t, s, ab.ScopePersonal, "a")
	b := newTrip(t, s, ab.ScopePersonal, "b")
	newTrip(t, s, ab.OrgScope("acme"), "c")
	if _, err := s.UpdateTopic(ctx, ab.ScopePersonal, b.ID, b.Rev, func(x *ab.Topic) error { x.State = ab.StateDismissed; return nil }); err != nil {
		t.Fatal(err)
	}
	live, err := s.ListTopics(ctx, ab.ScopePersonal, ListFilter{})
	if err != nil || len(live) != 1 || live[0].ID != a.ID {
		t.Fatalf("live list %+v %v", live, err)
	}
	all, _ := s.ListTopics(ctx, ab.ScopePersonal, ListFilter{IncludeArchived: true})
	if len(all) != 2 {
		t.Fatalf("with archived: %d", len(all))
	}
	dis, _ := s.ListTopics(ctx, ab.ScopePersonal, ListFilter{IncludeArchived: true, States: []ab.TopicState{ab.StateDismissed}})
	if len(dis) != 1 || dis[0].ID != b.ID {
		t.Fatalf("by state %+v", dis)
	}
}

func TestWithAtBackdatesCreatedAndFacts(t *testing.T) {
	s, _ := clockTest(t)
	at := time.Date(2026, 11, 10, 7, 0, 0, 0, time.UTC)
	ctx := WithAt(context.Background(), at)
	tp, err := s.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindTravel, Key: "old", Title: "Old trip"})
	if err != nil || !tp.CreatedAt.Equal(at) {
		t.Fatalf("created %v %v, want %v", tp.CreatedAt, err, at)
	}
	r, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, tp.Rev, FactInput{Slot: "return", Value: "AC342"})
	if err != nil || !r.Fact.RecordedAt.Equal(at) {
		t.Fatalf("fact recorded %v %v", r.Fact.RecordedAt, err)
	}
	evs, _ := s.Events(context.Background(), ab.ScopePersonal, tp.ID)
	for _, e := range evs {
		if !e.At.Equal(at) {
			t.Fatalf("event %s at %v, want %v", e.Kind, e.At, at)
		}
	}
}

func TestUserFactWithoutValidFromStillWins(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	u, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, tp.Rev, FactInput{Slot: "return", Value: "UA902", Origin: ab.OriginUser})
	if err != nil {
		t.Fatal(err)
	}
	older := now.Add(-48 * time.Hour)
	kept, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, u.Rev, FactInput{Slot: "return", Value: "AC342", ValidFrom: &older})
	if err != nil || kept.Changed || !kept.KeptUser {
		t.Fatalf("an older inferred fact beat the person's: %+v %v", kept, err)
	}
	newer := now.Add(time.Hour)
	won, err := s.SetFact(ctx, ab.ScopePersonal, tp.ID, u.Rev, FactInput{Slot: "return", Value: "DL40", ValidFrom: &newer})
	if err != nil || !won.Changed {
		t.Fatalf("a fact valid after the person said it must win: %+v %v", won, err)
	}
}
