package store

import (
	"context"
	"errors"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func TestMessagesThreadLineCountsRepliesNewestPeopleFirst(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	const conv = "channel:c1"
	root, err := s.AppendMessage(ctx, ab.ScopePersonal, Message{Conv: conv, Author: "afi", Text: "Your flight moved to 6 pm."})
	if err != nil || root.ID == "" || root.ID[:2] != "m_" || !root.At.Equal(*now) {
		t.Fatalf("root %+v %v", root, err)
	}
	for i, who := range []string{"me", "@dana", "me", "@raj"} {
		*now = now.Add(time.Minute)
		if _, err := s.AppendMessage(ctx, ab.ScopePersonal, Message{Conv: conv, ParentID: root.ID, Author: who, Text: "reply"}); err != nil {
			t.Fatalf("reply %d: %v", i, err)
		}
	}
	meta, err := s.MessagesMeta(ctx, ab.ScopePersonal, conv, []string{root.ID, "m_none"})
	if err != nil {
		t.Fatal(err)
	}
	line := meta[root.ID].Thread
	if line == nil || line.Replies != 4 || !line.LastAt.Equal(*now) {
		t.Fatalf("thread line %+v", line)
	}
	if got := line.People; len(got) != 3 || got[0] != "@raj" || got[1] != "me" || got[2] != "@dana" {
		t.Fatalf("people %v, want [@raj me @dana]", got)
	}
	if _, ok := meta["m_none"]; ok {
		t.Fatal("an id with nothing is in the map")
	}
	top, err := s.ConvMessages(ctx, ab.ScopePersonal, conv, time.Time{}, 50)
	if err != nil || len(top) != 1 || top[0].ID != root.ID {
		t.Fatalf("top-level %+v %v", top, err)
	}
	replies, err := s.Replies(ctx, ab.ScopePersonal, conv, root.ID)
	if err != nil || len(replies) != 4 || replies[0].Author != "me" || replies[3].Author != "@raj" {
		t.Fatalf("replies oldest first %+v %v", replies, err)
	}
	if other, _ := s.ConvMessages(ctx, ab.OrgScope("acme"), conv, time.Time{}, 50); len(other) != 0 {
		t.Fatal("another scope reads the channel")
	}
}

func TestMessagesChannelPagesOldestFirstBeforeAt(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	const conv = "channel:c1"
	var at []time.Time
	for _, text := range []string{"one", "two", "three", "four"} {
		*now = now.Add(time.Minute)
		m, err := s.AppendMessage(ctx, ab.ScopePersonal, Message{Conv: conv, Author: "me", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		at = append(at, m.At)
	}
	latest, _ := s.ConvMessages(ctx, ab.ScopePersonal, conv, time.Time{}, 2)
	if len(latest) != 2 || latest[0].Text != "three" || latest[1].Text != "four" {
		t.Fatalf("latest %+v", latest)
	}
	earlier, _ := s.ConvMessages(ctx, ab.ScopePersonal, conv, at[2], 50)
	if len(earlier) != 2 || earlier[0].Text != "one" || earlier[1].Text != "two" {
		t.Fatalf("before three %+v", earlier)
	}
}

func TestMessagesEditAndDeleteAreYoursOnlyAndKeepThePlace(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	const conv = "channel:c1"
	mine, _ := s.AppendMessage(ctx, ab.ScopePersonal, Message{Conv: conv, Author: "me", Text: "first"})
	afi, _ := s.AppendMessage(ctx, ab.ScopePersonal, Message{Conv: conv, Author: "afi", Text: "answer"})
	*now = now.Add(time.Minute)
	edited, err := s.EditMessage(ctx, ab.ScopePersonal, conv, mine.ID, "me", "first, fixed")
	if err != nil || edited.Text != "first, fixed" || edited.EditedAt == nil || !edited.EditedAt.Equal(*now) {
		t.Fatalf("edit %+v %v", edited, err)
	}
	if _, err := s.EditMessage(ctx, ab.ScopePersonal, conv, afi.ID, "me", "mine now"); !errors.Is(err, ErrNotYours) {
		t.Fatalf("editing Afi's message: %v", err)
	}
	if err := s.DeleteMessage(ctx, ab.ScopePersonal, conv, afi.ID, "me"); !errors.Is(err, ErrNotYours) {
		t.Fatalf("deleting Afi's message: %v", err)
	}
	if err := s.DeleteMessage(ctx, ab.ScopePersonal, conv, mine.ID, "me"); err != nil {
		t.Fatal(err)
	}
	top, _ := s.ConvMessages(ctx, ab.ScopePersonal, conv, time.Time{}, 50)
	if len(top) != 2 || top[0].ID != mine.ID || top[0].Text != "" || top[0].DeletedAt == nil {
		t.Fatalf("a deleted message keeps its place: %+v", top)
	}
	if _, err := s.EditMessage(ctx, ab.ScopePersonal, conv, mine.ID, "me", "back"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("editing a deleted message: %v", err)
	}
	if _, err := s.EditMessage(ctx, ab.OrgScope("acme"), conv, afi.ID, "afi", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another scope's message: %v", err)
	}
}

func TestMessagesReactionsGroupInFirstReactedOrderPerPerson(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	const conv = "home"
	id := "entry-42" // a desk-held home message
	react := func(emoji, by string, on bool) MessageMeta {
		t.Helper()
		*now = now.Add(time.Second)
		m, err := s.React(ctx, ab.ScopePersonal, conv, id, emoji, by, on)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	react("👍", "@dana", true)
	react("🎉", "me", true)
	react("👍", "me", true)
	m := react("👍", "me", true) // re-adding is a no-op
	if len(m.Reactions) != 2 || m.Reactions[0].Emoji != "👍" || m.Reactions[1].Emoji != "🎉" {
		t.Fatalf("groups %+v", m.Reactions)
	}
	if by := m.Reactions[0].By; len(by) != 2 || by[0] != "@dana" || by[1] != "me" || !m.Reactions[0].Mine {
		t.Fatalf("👍 group %+v", m.Reactions[0])
	}
	m = react("🎉", "me", false)
	if len(m.Reactions) != 1 || m.Reactions[0].Emoji != "👍" {
		t.Fatalf("after taking 🎉 back %+v", m.Reactions)
	}
	m = react("👍", "me", false)
	if len(m.Reactions) != 1 || m.Reactions[0].Mine || len(m.Reactions[0].By) != 1 {
		t.Fatalf("after taking 👍 back %+v", m.Reactions)
	}
	all, _ := s.MessagesMeta(ctx, ab.ScopePersonal, conv, []string{id})
	if len(all[id].Reactions) != 1 {
		t.Fatalf("meta %+v", all)
	}
}

func TestMessagesQuoteOfAHomeMessageIsItsMeta(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	start, end := 4, 10
	q := Quote{MessageID: "entry-7", Text: "flight", Start: &start, End: &end, Author: "afi"}
	if err := s.SetQuote(ctx, ab.ScopePersonal, "home", "client:abc", q); err != nil {
		t.Fatal(err)
	}
	meta, _ := s.MessagesMeta(ctx, ab.ScopePersonal, "home", []string{"client:abc"})
	got := meta["client:abc"].Quote
	if got == nil || got.MessageID != "entry-7" || got.Text != "flight" || *got.Start != 4 || *got.End != 10 || got.Author != "afi" {
		t.Fatalf("quote %+v", got)
	}
	if meta["client:abc"].Reactions == nil {
		t.Fatal("reactions is an empty list, not null")
	}
	reply, _ := s.AppendMessage(ctx, ab.ScopePersonal, Message{Conv: "home", ParentID: "entry-7", Author: "me", Text: "why?", Quote: &q})
	meta, _ = s.MessagesMeta(ctx, ab.ScopePersonal, "home", []string{reply.ID})
	if meta[reply.ID].Quote == nil || meta[reply.ID].Quote.Text != "flight" {
		t.Fatalf("an engine-held message's quote %+v", meta[reply.ID])
	}
}

func TestMessagesReactionMeaningsAreSeededAndEditable(t *testing.T) {
	ctx := context.Background()
	s, _ := clockTest(t)
	got, err := s.ReactionMeanings(ctx, ab.ScopePersonal)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"👍": MeaningConfirm, "✅": MeaningConfirm, "👎": MeaningLess}
	if len(got) != len(want) {
		t.Fatalf("seed %+v", got)
	}
	for _, m := range got {
		if want[m.Emoji] != m.Meaning {
			t.Fatalf("seed %+v", got)
		}
	}
	got, err = s.SetReactionMeaning(ctx, ab.ScopePersonal, "👍", MeaningNone)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = s.SetReactionMeaning(ctx, ab.ScopePersonal, "🙏", MeaningConfirm)
	if m, _ := s.ReactionMeaning(ctx, ab.ScopePersonal, "👍"); m != MeaningNone {
		t.Fatalf("👍 means %q after the edit (a seed must not come back)", m)
	}
	if m, _ := s.ReactionMeaning(ctx, ab.ScopePersonal, "🙏"); m != MeaningConfirm || len(got) != 4 {
		t.Fatalf("🙏 means %q; %+v", m, got)
	}
	if m, _ := s.ReactionMeaning(ctx, ab.ScopePersonal, "🎉"); m != MeaningNone {
		t.Fatalf("an unlisted emoji means %q", m)
	}
	if _, err := s.SetReactionMeaning(ctx, ab.ScopePersonal, "👍", "love"); err == nil {
		t.Fatal("an unknown meaning was kept")
	}
}

func TestMessagesActsAreKept(t *testing.T) {
	ctx := context.Background()
	s, now := clockTest(t)
	if err := s.RecordMessageAct(ctx, ab.ScopePersonal, MessageAct{Kind: "react", Conv: "home", MessageID: "entry-3", Emoji: "👍", Meaning: MeaningConfirm}); err != nil {
		t.Fatal(err)
	}
	acts, err := s.MessageActs(ctx, ab.ScopePersonal)
	if err != nil || len(acts) != 1 || acts[0].Emoji != "👍" || acts[0].MessageID != "entry-3" || !acts[0].At.Equal(*now) {
		t.Fatalf("acts %+v %v", acts, err)
	}
}
