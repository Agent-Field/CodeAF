package store

import (
	"context"
	"errors"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func TestHomeChatIsOnePerScopeAndPagesBySeq(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	chat, err := s.HomeChat(ctx, ab.ScopePersonal)
	if err != nil || chat.ID == "" {
		t.Fatalf("home chat: %+v %v", chat, err)
	}
	again, _ := s.HomeChat(ctx, ab.ScopePersonal)
	if again.ID != chat.ID {
		t.Fatalf("second home chat %s, want %s", again.ID, chat.ID)
	}
	org, _ := s.HomeChat(ctx, ab.OrgScope("acme"))
	if org.ID == chat.ID {
		t.Fatal("org scope shares the personal home chat")
	}
	var seqs []int64
	for _, text := range []string{"one", "two", "three", "four"} {
		it, err := s.AppendHomeItem(ctx, ab.ScopePersonal, chat.ID, HomeItem{Type: "message", Author: ab.AuthorMe, Text: text, Group: "fyi"})
		if err != nil {
			t.Fatal(err)
		}
		if !it.At.Equal(*now) || it.Group != "fyi" {
			t.Fatalf("appended %+v", it)
		}
		seqs = append(seqs, it.Seq)
	}
	latest, _ := s.HomeItems(ctx, ab.ScopePersonal, chat.ID, 0, 0, 2)
	if len(latest) != 2 || latest[0].Text != "three" || latest[1].Text != "four" {
		t.Fatalf("latest page %+v", latest)
	}
	before, _ := s.HomeItems(ctx, ab.ScopePersonal, chat.ID, 0, seqs[2], 10)
	if len(before) != 2 || before[0].Text != "one" {
		t.Fatalf("before page %+v", before)
	}
	after, _ := s.HomeItems(ctx, ab.ScopePersonal, chat.ID, seqs[0], 0, 2)
	if len(after) != 2 || after[0].Text != "two" || after[1].Text != "three" {
		t.Fatalf("after page %+v", after)
	}
	if err := s.SetHomeSeen(ctx, ab.ScopePersonal, chat.ID, seqs[3], *now); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeSeen(ctx, ab.ScopePersonal, chat.ID, seqs[0], *now); err != nil {
		t.Fatal(err)
	}
	chat, _ = s.HomeChat(ctx, ab.ScopePersonal)
	if chat.SeenSeq != seqs[3] || chat.SeenAt == nil {
		t.Fatalf("seen went backwards: %+v", chat)
	}
}

func TestHomeRefusesAnotherScope(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	chat, _ := s.HomeChat(ctx, ab.ScopePersonal)
	it, _ := s.AppendHomeItem(ctx, ab.ScopePersonal, chat.ID, HomeItem{Type: "message", Author: ab.AuthorMe, Text: "hi"})
	org := ab.OrgScope("acme")
	if _, err := s.AppendHomeItem(ctx, org, chat.ID, HomeItem{Type: "message", Author: ab.AuthorMe}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("append across scope: %v", err)
	}
	if _, err := s.HomeItems(ctx, org, chat.ID, 0, 0, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read across scope: %v", err)
	}
	if err := s.StubItem(ctx, org, chat.ID, it.Seq, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stub across scope: %v", err)
	}
	if err := s.SetLiveCard(ctx, org, chat.ID, "tp_x", it.Seq, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("live card across scope: %v", err)
	}
	if _, err := s.LiveCard(ctx, org, chat.ID, "tp_x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read live card across scope: %v", err)
	}
	if err := s.SetHomeSeen(ctx, org, chat.ID, it.Seq, *now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("seen across scope: %v", err)
	}
	orgTrip := newTrip(t, s, org, "booking:ORG1")
	if err := s.SetLiveCard(ctx, ab.ScopePersonal, chat.ID, orgTrip.ID, 0, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("live card naming another scope's thread: %v", err)
	}
	if err := s.StubItem(ctx, ab.ScopePersonal, chat.ID, it.Seq, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a message was stubbed: %v", err)
	}
}

func TestAnchorThreadRowStubsTheOldRowOnce(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	chat, _ := s.HomeChat(ctx, ab.ScopePersonal)
	first, err := s.AnchorThreadRow(ctx, ab.ScopePersonal, chat.ID, 0, "", HomeItem{Type: "thread_row", Author: ab.AuthorAfi, TopicID: tp.ID, Group: "needs_you"})
	if err != nil {
		t.Fatal(err)
	}
	card, err := s.LiveCard(ctx, ab.ScopePersonal, chat.ID, tp.ID)
	if err != nil || card.Seq != first.Seq {
		t.Fatalf("live card %+v %v", card, err)
	}
	// A plan made against an old live row is stale.
	if _, err := s.AnchorThreadRow(ctx, ab.ScopePersonal, chat.ID, 0, "", HomeItem{Type: "thread_row", TopicID: tp.ID}); !errors.Is(err, ErrStale) {
		t.Fatalf("anchor over a live row without stubbing it: %v", err)
	}
	second, err := s.AnchorThreadRow(ctx, ab.ScopePersonal, chat.ID, first.Seq, "#travel · moved down", HomeItem{Type: "thread_row", Author: ab.AuthorAfi, TopicID: tp.ID, LeadIn: "Update on Boston trip:"})
	if err != nil {
		t.Fatal(err)
	}
	items, _ := s.HomeItems(ctx, ab.ScopePersonal, chat.ID, 0, 0, 10)
	if len(items) != 2 || items[0].Type != "stub" || items[0].Text != "#travel · moved down" || items[0].TopicID != tp.ID ||
		items[1].Seq != second.Seq || items[1].Type != "thread_row" {
		t.Fatalf("after re-anchor %+v", items)
	}
	card, _ = s.LiveCard(ctx, ab.ScopePersonal, chat.ID, tp.ID)
	if card.Seq != second.Seq {
		t.Fatalf("live card %d, want %d", card.Seq, second.Seq)
	}
	if err := s.SetLiveCard(ctx, ab.ScopePersonal, chat.ID, tp.ID, 0, true); err != nil {
		t.Fatal(err)
	}
	card, _ = s.LiveCard(ctx, ab.ScopePersonal, chat.ID, tp.ID)
	if card.Seq != second.Seq || !card.Discussed {
		t.Fatalf("discussed kept the row? %+v", card)
	}
}

func TestThreadReadsCountsActorsAndArchive(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	tp := newTrip(t, s, ab.ScopePersonal, "booking:QX7")
	for i := 0; i < 3; i++ {
		if _, err := s.AppendPost(ctx, ab.ScopePersonal, ab.Post{TopicID: tp.ID, Author: ab.AuthorAfi, Kind: ab.PostNew}); err != nil {
			t.Fatal(err)
		}
	}
	counts, err := s.PostCounts(ctx, ab.ScopePersonal)
	if err != nil || counts[tp.ID] != 3 {
		t.Fatalf("post counts %v %v", counts, err)
	}
	if c, _ := s.PostCounts(ctx, ab.OrgScope("acme")); c[tp.ID] != 0 {
		t.Fatalf("post counts cross scope %v", c)
	}
	sig, _, err := s.InsertSignal(ctx, ab.Signal{Source: ab.SourceGmail, ExternalID: "m1", Scope: ab.ScopePersonal,
		OccurredAt: *now, ReceivedAt: *now, Actors: []string{"alerts@aircanada.com", "me@example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSignalTriage(ctx, ab.ScopePersonal, sig.ID, nil, tp.ID); err != nil {
		t.Fatal(err)
	}
	actors, err := s.ThreadActors(ctx, ab.ScopePersonal, tp.ID)
	if err != nil || len(actors) != 2 || actors[0] != "alerts@aircanada.com" {
		t.Fatalf("actors %v %v", actors, err)
	}
	if _, err := s.ThreadActors(ctx, ab.OrgScope("acme"), tp.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("actors cross scope: %v", err)
	}
	ch, err := s.CreateTopic(ctx, ab.Topic{Scope: ab.ScopePersonal, Kind: ab.KindTravel, Key: "channel:travel", Title: "travel", Class: ab.ClassCollection, Origin: ab.OriginAuto})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ArchiveChannel(ctx, ab.ScopePersonal, ch.ID, ch.Rev+1); !errors.Is(err, ErrStale) {
		t.Fatalf("archive stale rev: %v", err)
	}
	if _, err := s.ArchiveChannel(ctx, ab.ScopePersonal, tp.ID, tp.Rev); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archive a thread as a channel: %v", err)
	}
	got, err := s.ArchiveChannel(ctx, ab.ScopePersonal, ch.ID, ch.Rev)
	if err != nil || got.ArchivedAt == nil || got.Rev != ch.Rev+1 {
		t.Fatalf("archived %+v %v", got, err)
	}
	live, _ := s.ListTopics(ctx, ab.ScopePersonal, ListFilter{Class: ab.ClassCollection})
	if len(live) != 0 {
		t.Fatalf("archived channel still listed: %d", len(live))
	}
	_ = time.Second
}
