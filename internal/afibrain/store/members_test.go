package store

import (
	"context"
	"errors"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func newCollection(t *testing.T, s *Store, scope ab.Scope, name string) ab.Topic {
	t.Helper()
	c, err := s.CreateTopic(context.Background(), ab.Topic{Scope: scope, Kind: ab.KindGeneric, Class: ab.ClassCollection, Key: "channel:" + name, Title: name, Origin: ab.OriginAuto})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMembersRemovedByYouStayRemoved(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	col := newCollection(t, s, ab.ScopePersonal, "Travel")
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
	col := newCollection(t, s, ab.ScopePersonal, "Travel")
	org := newTrip(t, s, ab.OrgScope("acme"), "c")
	if err := s.AddMember(ctx, ab.ScopePersonal, col.ID, org.ID, ab.MemberByYou); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross scope member: %v", err)
	}
	if _, err := s.MembersOf(ctx, ab.OrgScope("acme"), col.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross scope members: %v", err)
	}
}

func TestAThreadLivesInOneChannel(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	travel := newCollection(t, s, ab.ScopePersonal, "#Travel")
	if travel.Title != "travel" {
		t.Fatalf("channel name %q, want travel", travel.Title)
	}
	if _, err := s.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindGeneric, Class: ab.ClassCollection, Key: "channel:travel2", Title: "travel"}); !errors.Is(err, ErrChannelNameTaken) {
		t.Fatalf("duplicate channel name: %v", err)
	}
	if _, err := s.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindGeneric, Class: ab.ClassCollection, Key: "channel:q3", Title: "q3 deals"}); err == nil {
		t.Fatal("a channel name must be one lowercase word")
	}
	if c, err := s.FindChannelByName(ctx, ab.ScopePersonal, "#travel"); err != nil || c.ID != travel.ID {
		t.Fatalf("find by name %+v %v", c, err)
	}
	money := newCollection(t, s, ab.ScopePersonal, "money")
	trip := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	if err := s.AddMember(ctx, ab.ScopePersonal, travel.ID, trip.ID, ab.MemberByKind); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMember(ctx, ab.ScopePersonal, money.ID, trip.ID, ab.MemberByKind); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTopic(ctx, ab.ScopePersonal, trip.ID)
	if got.Channel != travel.ID || len(got.Collections) != 1 {
		t.Fatalf("a rule moved a placed thread: channel %s collections %v", got.Channel, got.Collections)
	}
	if err := s.AddMember(ctx, ab.ScopePersonal, money.ID, trip.ID, ab.MemberByYou); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTopic(ctx, ab.ScopePersonal, trip.ID)
	if got.Channel != money.ID {
		t.Fatalf("you moving it must win: %s", got.Channel)
	}
	if ms, _ := s.MembersOf(ctx, ab.ScopePersonal, travel.ID); len(ms) != 0 {
		t.Fatalf("old channel still lists it: %+v", ms)
	}
	if list, _ := s.ListTopics(ctx, ab.ScopePersonal, ListFilter{CollectionID: money.ID}); len(list) != 1 || list[0].ID != trip.ID {
		t.Fatalf("channel listing %+v", list)
	}
	if err := s.RemoveMember(ctx, ab.ScopePersonal, money.ID, trip.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetTopic(ctx, ab.ScopePersonal, trip.ID); got.Channel != "" {
		t.Fatalf("removed thread still placed in %s", got.Channel)
	}
}

func TestRenameAChannel(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	travel := newCollection(t, s, ab.ScopePersonal, "travel")
	newCollection(t, s, ab.ScopePersonal, "money")
	got, err := s.UpdateTopic(ctx, ab.ScopePersonal, travel.ID, travel.Rev, func(x *ab.Topic) error { x.Title = "#Trips"; return nil })
	if err != nil || got.Title != "trips" {
		t.Fatalf("rename %+v %v", got, err)
	}
	if c, err := s.FindChannelByName(ctx, ab.ScopePersonal, "trips"); err != nil || c.ID != travel.ID {
		t.Fatalf("renamed channel not found by name: %v", err)
	}
	if _, err := s.UpdateTopic(ctx, ab.ScopePersonal, travel.ID, got.Rev, func(x *ab.Topic) error { x.Title = "money"; return nil }); !errors.Is(err, ErrChannelNameTaken) {
		t.Fatalf("rename onto a taken name: %v", err)
	}
	if _, err := s.UpdateTopic(ctx, ab.ScopePersonal, travel.ID, got.Rev, func(x *ab.Topic) error { x.Title = "two words"; return nil }); err == nil {
		t.Fatal("a channel name must stay one word")
	}
}
