package store

import (
	"context"
	"errors"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func newCollection(t *testing.T, s *Store, scope ab.Scope) ab.Topic {
	t.Helper()
	c, err := s.CreateTopic(context.Background(), ab.Topic{Scope: scope, Kind: ab.KindTravel, Class: ab.ClassCollection, Key: "collection:travel", Title: "Travel", Origin: ab.OriginAuto, Rule: &ab.CollectRule{Kinds: []ab.Kind{ab.KindTravel}}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMembersRemovedByYouStayRemoved(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	col := newCollection(t, s, ab.ScopePersonal)
	if !col.Pinned {
		t.Fatal("collections are always pinned")
	}
	trip := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	if err := s.AddMember(ctx, ab.ScopePersonal, col.ID, trip.ID, ab.MemberByKind); err != nil {
		t.Fatal(err)
	}
	ms, _ := s.MembersOf(ctx, ab.ScopePersonal, col.ID)
	if len(ms) != 1 || ms[0].TopicID != trip.ID || ms[0].Reason != ab.MemberByKind {
		t.Fatalf("members %+v", ms)
	}
	cs, _ := s.CollectionsOf(ctx, ab.ScopePersonal, trip.ID)
	if len(cs) != 1 || cs[0].CollectionID != col.ID {
		t.Fatalf("collections of %+v", cs)
	}
	got, _ := s.GetTopic(ctx, ab.ScopePersonal, trip.ID)
	if len(got.Collections) != 1 || got.Collections[0] != col.ID {
		t.Fatalf("topic.Collections %v", got.Collections)
	}
	if err := s.RemoveMember(ctx, ab.ScopePersonal, col.ID, trip.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMember(ctx, ab.ScopePersonal, col.ID, trip.ID, ab.MemberByKind); err != nil {
		t.Fatal(err)
	}
	if ms, _ := s.MembersOf(ctx, ab.ScopePersonal, col.ID); len(ms) != 0 {
		t.Fatalf("a rule re-added a topic you removed: %+v", ms)
	}
	if err := s.AddMember(ctx, ab.ScopePersonal, col.ID, trip.ID, ab.MemberByYou); err != nil {
		t.Fatal(err)
	}
	if ms, _ := s.MembersOf(ctx, ab.ScopePersonal, col.ID); len(ms) != 1 || ms[0].Reason != ab.MemberByYou {
		t.Fatalf("you re-adding must win: %+v", ms)
	}
}

func TestMembersRefuseCasesAsCollectionsAndOtherScopes(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	a := newTrip(t, s, ab.ScopePersonal, "a")
	b := newTrip(t, s, ab.ScopePersonal, "b")
	if err := s.AddMember(ctx, ab.ScopePersonal, a.ID, b.ID, ab.MemberByYou); err == nil {
		t.Fatal("a case took members")
	}
	col := newCollection(t, s, ab.ScopePersonal)
	org := newTrip(t, s, ab.OrgScope("acme"), "c")
	if err := s.AddMember(ctx, ab.ScopePersonal, col.ID, org.ID, ab.MemberByYou); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross scope member: %v", err)
	}
	if _, err := s.MembersOf(ctx, ab.OrgScope("acme"), col.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross scope members: %v", err)
	}
}
