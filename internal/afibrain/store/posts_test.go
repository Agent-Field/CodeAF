package store

import (
	"context"
	"errors"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func TestPostsStreamAndSeenNeverGoesBack(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	p1, err := s.AppendPost(ctx, ab.ScopePersonal, ab.Post{TopicID: tp.ID, Author: ab.AuthorAfi, Kind: ab.PostNew, Item: ab.Item{Kind: ab.ItemNew, Head: []ab.Segment{ab.T("Return cancelled")}}})
	if err != nil || p1.Seq == 0 {
		t.Fatalf("append: %+v %v", p1, err)
	}
	p2, _ := s.AppendPost(ctx, ab.ScopePersonal, ab.Post{TopicID: tp.ID, Author: ab.AuthorAfi, Kind: ab.PostDelta, Item: ab.Item{Kind: ab.ItemDelta, Slot: "return", From: "AC342", To: "UA902"}})
	got, _ := s.GetTopic(ctx, ab.ScopePersonal, tp.ID)
	if !got.Unread() || got.LastPostSeq != p2.Seq || got.LastPostAt == nil {
		t.Fatalf("unread counters %+v", got)
	}
	posts, err := s.Posts(ctx, ab.ScopePersonal, tp.ID, p1.Seq, 10)
	if err != nil || len(posts) != 1 || posts[0].Item.To != "UA902" {
		t.Fatalf("posts after %d: %+v %v", p1.Seq, posts, err)
	}
	if err := s.MarkSeen(ctx, ab.ScopePersonal, tp.ID, p2.Seq); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkSeen(ctx, ab.ScopePersonal, tp.ID, p1.Seq); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTopic(ctx, ab.ScopePersonal, tp.ID)
	if got.Unread() || got.SeenSeq != p2.Seq {
		t.Fatalf("seen went backwards: %d", got.SeenSeq)
	}
	if _, err := s.AppendPost(ctx, ab.OrgScope("acme"), ab.Post{TopicID: tp.ID, Author: ab.AuthorAfi, Kind: ab.PostNew}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross scope post: %v", err)
	}
	if _, err := s.Posts(ctx, ab.OrgScope("acme"), tp.ID, 0, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross scope read: %v", err)
	}
	if err := s.MarkSeen(ctx, ab.OrgScope("acme"), tp.ID, p2.Seq); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross scope seen: %v", err)
	}
}

func TestMuteAndPinTakeTheRevision(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	m, err := s.SetMuted(ctx, ab.ScopePersonal, tp.ID, tp.Rev, true)
	if err != nil || !m.Muted {
		t.Fatalf("mute %+v %v", m, err)
	}
	if _, err := s.SetPinned(ctx, ab.ScopePersonal, tp.ID, tp.Rev, true); !errors.Is(err, ErrStale) {
		t.Fatalf("stale pin: %v", err)
	}
	p, err := s.SetPinned(ctx, ab.ScopePersonal, tp.ID, m.Rev, true)
	if err != nil || !p.Pinned {
		t.Fatalf("pin %+v %v", p, err)
	}
}
