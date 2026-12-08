package brain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

var _ wire.Messages = (*brain.Brain)(nil)

func TestChannelPostIsAnsweredAboutExactlyTheQuote(t *testing.T) {
	w := newWorld(t)
	conv := wire.ConvChannelPrefix + w.travel.ID
	w.comp.replies = []string{"It leaves at 6 pm now."}
	first, err := w.b.ChannelPost(ctx, personal, wire.ChannelPostParams{ID: w.travel.ID, Text: "Book the train instead."})
	if err != nil || len(first) != 2 || first[0].Author != "me" || first[1].Author != "afi" || first[0].Conv != conv {
		t.Fatalf("post %+v %v", first, err)
	}
	w.tick(time.Minute)
	q := &wire.Quote{MessageID: first[1].ID, Text: "6 pm", Author: "afi"}
	out, err := w.b.ChannelPost(ctx, personal, wire.ChannelPostParams{ID: w.travel.ID, Text: "Which timezone?", Quote: q})
	if err != nil || len(out) != 2 || out[0].Quote == nil || out[0].Quote.Text != "6 pm" || out[1].Text == "" {
		t.Fatalf("quoted post %+v %v", out, err)
	}
	user := w.comp.reqs[len(w.comp.reqs)-1].User
	if !strings.Contains(user, `"6 pm"`) || !strings.Contains(user, "Which timezone?") || !strings.Contains(user, "#travel") {
		t.Fatalf("the prompt does not carry the quote, the channel and the message:\n%s", user)
	}
	page, err := w.b.ChannelMessages(ctx, personal, wire.ChannelMessagesParams{ID: w.travel.ID})
	if err != nil || len(page.Messages) != 4 || page.Messages[0].Text != "Book the train instead." {
		t.Fatalf("channel messages %+v %v", page, err)
	}
	if page.Meta[out[0].ID].Quote == nil {
		t.Fatalf("meta carries the quote: %+v", page.Meta)
	}
	if _, err := w.b.ChannelPost(ctx, personal, wire.ChannelPostParams{ID: w.trip.ID, Text: "hi"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("posting to a thread as a channel: %v", err)
	}
}

func TestThreadReplyIsAnsweredWhenTheRootIsAfisOrAfiIsMentioned(t *testing.T) {
	w := newWorld(t)
	// A desk-held home root by Afi: Afi answers with the root as context.
	out, err := w.b.MessageReply(ctx, personal, wire.MessageReplyParams{Conv: wire.ConvHome, ParentID: "entry-9",
		Text: "Why that one?", ParentAuthor: "afi", ParentText: "I'd take the earlier flight."})
	if err != nil || len(out) != 2 || out[0].ParentID != "entry-9" || out[1].ParentID != "entry-9" || out[1].Author != "afi" {
		t.Fatalf("reply on Afi's root %+v %v", out, err)
	}
	if user := w.comp.reqs[len(w.comp.reqs)-1].User; !strings.Contains(user, "I'd take the earlier flight.") || !strings.Contains(user, "Why that one?") {
		t.Fatalf("the prompt lacks the root:\n%s", user)
	}
	w.tick(time.Minute)
	again, _ := w.b.MessageReply(ctx, personal, wire.MessageReplyParams{Conv: wire.ConvHome, ParentID: "entry-9",
		Text: "And the hotel?", ParentAuthor: "afi", ParentText: "I'd take the earlier flight."})
	if len(again) != 2 || !strings.Contains(w.comp.reqs[len(w.comp.reqs)-1].User, "Why that one?") {
		t.Fatalf("earlier replies are context: %+v", again)
	}
	// A root by someone else: only a mention of @afi gets an answer.
	calls := len(w.comp.reqs)
	quiet, err := w.b.MessageReply(ctx, personal, wire.MessageReplyParams{Conv: wire.ConvHome, ParentID: "entry-10",
		Text: "noted", ParentAuthor: "@dana", ParentText: "Standup moved."})
	if err != nil || len(quiet) != 1 || len(w.comp.reqs) != calls {
		t.Fatalf("Afi answered a reply that did not ask it: %+v %v", quiet, err)
	}
	asked, _ := w.b.MessageReply(ctx, personal, wire.MessageReplyParams{Conv: wire.ConvHome, ParentID: "entry-10",
		Text: "@Afi can you move my 1:1?", ParentAuthor: "@dana", ParentText: "Standup moved."})
	if len(asked) != 2 {
		t.Fatalf("a mention of @afi went unanswered: %+v", asked)
	}
	th, err := w.b.ThreadMessages(ctx, personal, wire.ThreadMessagesParams{Conv: wire.ConvHome, ParentID: "entry-10"})
	if err != nil || len(th.Replies) != 3 || th.Root != nil {
		t.Fatalf("home thread %+v %v", th, err)
	}
	meta, _ := w.b.MessagesMeta(ctx, personal, wire.ConvHome, []string{"entry-9", "entry-10"})
	if meta["entry-9"].Thread == nil || meta["entry-9"].Thread.Replies != 4 || meta["entry-10"].Thread.Replies != 3 {
		t.Fatalf("thread lines %+v", meta)
	}
}

func TestChannelThreadReplyAlsoSentJoinsTheChannelQuotingTheRoot(t *testing.T) {
	w := newWorld(t)
	posted, _ := w.b.ChannelPost(ctx, personal, wire.ChannelPostParams{ID: w.money.ID, Text: "What's the invoice total?"})
	root := posted[1] // Afi's answer is the root
	w.tick(time.Minute)
	out, err := w.b.MessageReply(ctx, personal, wire.MessageReplyParams{Conv: wire.ConvChannelPrefix + w.money.ID, ParentID: root.ID,
		Text: "Pay it Friday.", AlsoSend: true})
	if err != nil || len(out) != 2 || !out[0].AlsoSent || out[1].Author != "afi" {
		t.Fatalf("also-sent reply on Afi's root %+v %v", out, err)
	}
	page, _ := w.b.ChannelMessages(ctx, personal, wire.ChannelMessagesParams{ID: w.money.ID})
	last := page.Messages[len(page.Messages)-1]
	if len(page.Messages) != 3 || last.Text != "Pay it Friday." || last.Quote == nil || last.Quote.MessageID != root.ID || last.Quote.Author != "afi" {
		t.Fatalf("channel after also-send %+v", page.Messages)
	}
	th, _ := w.b.ThreadMessages(ctx, personal, wire.ThreadMessagesParams{Conv: wire.ConvChannelPrefix + w.money.ID, ParentID: root.ID})
	if th.Root == nil || th.Root.Author != "afi" || len(th.Replies) != 2 {
		t.Fatalf("channel thread %+v", th)
	}
	if _, err := w.b.MessageReply(ctx, personal, wire.MessageReplyParams{Conv: wire.ConvChannelPrefix + w.money.ID, ParentID: "m_gone", Text: "x"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a reply to a missing channel message: %v", err)
	}
}

func TestReactionOnAfiTeachesByItsMeaningAndIsAlwaysKept(t *testing.T) {
	w := newWorld(t)
	react := func(emoji, author string, on bool) {
		t.Helper()
		if _, err := w.b.MessageReact(ctx, personal, wire.MessageReactParams{Conv: wire.ConvHome, MessageID: "entry-1",
			Emoji: emoji, On: on, MessageAuthor: author, MessageText: "I moved your 1:1."}); err != nil {
			t.Fatal(err)
		}
	}
	policies := func() []store.Policy {
		ps, err := w.st.PoliciesFor(ctx, personal, brain.ActionAfiMessage)
		if err != nil {
			t.Fatal(err)
		}
		return ps
	}
	react("🎉", "afi", true) // means nothing: kept as an act, teaches nothing
	if len(policies()) != 0 {
		t.Fatalf("a none reaction taught %+v", policies())
	}
	react("👍", "afi", true)
	ps := policies()
	if len(ps) != 1 || ps[0].Effect != store.EffectAct || ps[0].Origin != store.PolicyAnswer {
		t.Fatalf("👍 taught %+v", ps)
	}
	react("👍", "afi", false) // taking it back undoes nothing
	if len(policies()) != 1 {
		t.Fatal("taking a reaction back undid what it taught")
	}
	react("👎", "afi", true)
	if ps := policies(); ps[0].Effect != store.EffectSuppress || ps[0].Origin != store.PolicyDismissal {
		t.Fatalf("👎 taught %+v", ps)
	}
	react("👎", "@dana", true) // not Afi's message: nothing to learn, no act
	acts, _ := w.st.MessageActs(ctx, personal)
	if len(acts) != 3 || acts[0].Emoji != "🎉" || acts[0].Meaning != store.MeaningNone || acts[2].Meaning != store.MeaningLess {
		t.Fatalf("acts %+v", acts)
	}
	if _, err := w.b.SetReactionMeaning(ctx, personal, wire.ReactionMeaningParams{Emoji: "🎉", Meaning: store.MeaningConfirm}); err != nil {
		t.Fatal(err)
	}
	react("🎉", "afi", false)
	react("🎉", "afi", true)
	if ps := policies(); ps[0].Effect != store.EffectAct {
		t.Fatalf("an edited meaning did not teach: %+v", ps)
	}
}

func TestReactionOnAnEngineHeldMessageReadsItsAuthor(t *testing.T) {
	w := newWorld(t)
	posted, _ := w.b.ChannelPost(ctx, personal, wire.ChannelPostParams{ID: w.travel.ID, Text: "Status?"})
	meta, err := w.b.MessageReact(ctx, personal, wire.MessageReactParams{Conv: wire.ConvChannelPrefix + w.travel.ID, MessageID: posted[1].ID, Emoji: "👍", On: true})
	if err != nil || len(meta.Reactions) != 1 || !meta.Reactions[0].Mine {
		t.Fatalf("react %+v %v", meta, err)
	}
	ps, _ := w.st.PoliciesFor(ctx, personal, brain.ActionAfiMessage)
	if len(ps) != 1 || ps[0].Match["conv"] != wire.ConvChannelPrefix+w.travel.ID {
		t.Fatalf("policies %+v", ps)
	}
	if _, err := w.b.MessageReact(ctx, personal, wire.MessageReactParams{Conv: wire.ConvChannelPrefix + w.travel.ID, MessageID: "m_gone", Emoji: "👍", On: true}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a reaction on a missing channel message: %v", err)
	}
}

// A reaction is a badge and a lesson, never a turn (owner, Round 3, 2026-12-04: a 👍 on Afi's reply drew a
// fresh "👍" reply from Afi). Reacting asks the model nothing and posts nothing, on Afi's message or anyone's.
func TestAReactionOnAfisReplyPostsNoReplyAndAsksTheModelNothing(t *testing.T) {
	w := newWorld(t)
	posted, err := w.b.ChannelPost(ctx, personal, wire.ChannelPostParams{ID: w.travel.ID, Text: "Status?"})
	if err != nil || len(posted) != 2 || posted[1].Author != "afi" {
		t.Fatalf("post %+v %v", posted, err)
	}
	before, _ := w.b.ChannelMessages(ctx, personal, wire.ChannelMessagesParams{ID: w.travel.ID})
	asked := len(w.comp.reqs)
	for _, on := range []bool{true, false, true} {
		if _, err := w.b.MessageReact(ctx, personal, wire.MessageReactParams{Conv: wire.ConvChannelPrefix + w.travel.ID,
			MessageID: posted[1].ID, Emoji: "👍", On: on}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.b.MessageReact(ctx, personal, wire.MessageReactParams{Conv: wire.ConvHome, MessageID: "entry-1",
		Emoji: "👍", On: true, MessageAuthor: "afi", MessageText: "I moved your 1:1."}); err != nil {
		t.Fatal(err)
	}
	after, _ := w.b.ChannelMessages(ctx, personal, wire.ChannelMessagesParams{ID: w.travel.ID})
	if len(after.Messages) != len(before.Messages) {
		t.Fatalf("a reaction posted %d message(s)", len(after.Messages)-len(before.Messages))
	}
	if len(w.comp.reqs) != asked {
		t.Fatalf("a reaction asked the model %d time(s)", len(w.comp.reqs)-asked)
	}
}

func TestSteerJoinsTheAgentChannelsMessages(t *testing.T) {
	w := newWorld(t)
	if err := w.b.ChannelSteered(ctx, personal, w.news.ID, "add robotics", "Now also covers robotics."); err != nil {
		t.Fatal(err)
	}
	if err := w.b.ChannelSteered(ctx, personal, w.news.ID, "", "I've updated #news: its budget is $5 a month."); err != nil {
		t.Fatal(err)
	}
	page, _ := w.b.ChannelMessages(ctx, personal, wire.ChannelMessagesParams{ID: w.news.ID})
	if len(page.Messages) != 3 || page.Messages[0].Author != "me" || page.Messages[1].Author != "afi" || page.Messages[2].Author != "afi" {
		t.Fatalf("agent channel stream %+v", page.Messages)
	}
}

func TestMessageEditAndDeleteAreYoursOnly(t *testing.T) {
	w := newWorld(t)
	conv := wire.ConvChannelPrefix + w.travel.ID
	posted, _ := w.b.ChannelPost(ctx, personal, wire.ChannelPostParams{ID: w.travel.ID, Text: "Status?"})
	edited, err := w.b.MessageEdit(ctx, personal, wire.MessageEditParams{Conv: conv, ID: posted[0].ID, Text: "Status, please?"})
	if err != nil || edited.Text != "Status, please?" || edited.EditedAt == nil {
		t.Fatalf("edit %+v %v", edited, err)
	}
	if _, err := w.b.MessageEdit(ctx, personal, wire.MessageEditParams{Conv: conv, ID: posted[1].ID, Text: "x"}); !errors.Is(err, store.ErrNotYours) {
		t.Fatalf("editing Afi's: %v", err)
	}
	if err := w.b.MessageDelete(ctx, personal, wire.MessageDeleteParams{Conv: conv, ID: posted[0].ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.b.ChannelMessages(ctx, personal, wire.ChannelMessagesParams{ID: w.trip.ID}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a thread read as a channel: %v", err)
	}
}

func TestAThanksGetsAfisThumbsUpNotWords(t *testing.T) {
	w := newWorld(t)
	out, err := w.b.MessageReply(ctx, personal, wire.MessageReplyParams{Conv: wire.ConvHome, ParentID: "entry-1",
		Text: "ok thanks", ParentAuthor: "afi", ParentText: "Booked the 6 pm train."})
	if err != nil || len(out) != 1 || len(w.comp.reqs) != 0 {
		t.Fatalf("a thanks is kept and answered without a model call: %+v %v (%d calls)", out, err, len(w.comp.reqs))
	}
	meta, _ := w.b.MessagesMeta(ctx, personal, wire.ConvHome, []string{out[0].ID})
	if rs := meta[out[0].ID].Reactions; len(rs) != 1 || rs[0].Emoji != "👍" || len(rs[0].By) != 1 || rs[0].By[0] != "afi" {
		t.Fatalf("Afi's 👍 on the thanks: %+v", rs)
	}
	// A message the model finds needs no words gets the same 👍.
	w.comp.replies = []string{"👍"}
	out, err = w.b.MessageReply(ctx, personal, wire.MessageReplyParams{Conv: wire.ConvHome, ParentID: "entry-1",
		Text: "that works for me, appreciate it", ParentAuthor: "afi", ParentText: "Booked the 6 pm train."})
	if err != nil || len(out) != 1 {
		t.Fatalf("a 👍 answer is a reaction, not a message: %+v %v", out, err)
	}
	if !strings.Contains(w.comp.reqs[0].System, "answer with only 👍") {
		t.Fatalf("the prompt says when a 👍 is the answer:\n%s", w.comp.reqs[0].System)
	}
}

func TestAFailedAnswerIsUnansweredAndRetryKeepsOneMessage(t *testing.T) {
	w := newWorld(t)
	w.comp.err = errors.New("afibrain: the configured model has no available price")
	ask := wire.MessageReplyParams{Conv: wire.ConvHome, ParentID: "entry-2", Text: "Which hotel?", ParentAuthor: "afi", ParentText: "Booked the train."}
	out, err := w.b.MessageReply(ctx, personal, ask)
	var u *wire.Unanswered
	if !errors.As(err, &u) || u.Reason != "the configured model has no available price" || len(out) != 1 || out[0].Author != "me" {
		t.Fatalf("a failed answer keeps your reply and says why, in no one's name: %+v %v", out, err)
	}
	w.comp.err = nil
	w.tick(time.Minute)
	ask.Retry = true
	out, err = w.b.MessageReply(ctx, personal, ask)
	if err != nil || len(out) != 2 || out[1].Author != "afi" {
		t.Fatalf("retry answers: %+v %v", out, err)
	}
	th, _ := w.b.ThreadMessages(ctx, personal, wire.ThreadMessagesParams{Conv: wire.ConvHome, ParentID: "entry-2"})
	if len(th.Replies) != 2 || th.Replies[0].Text != "Which hotel?" || th.Replies[1].Author != "afi" {
		t.Fatalf("retry keeps your reply once: %+v", th.Replies)
	}
	// A channel post the same way.
	w.comp.err = errors.New("afibrain: the model call failed: timeout")
	post := wire.ChannelPostParams{ID: w.travel.ID, Text: "Any delays?"}
	if out, err := w.b.ChannelPost(ctx, personal, post); !errors.As(err, &u) || len(out) != 1 {
		t.Fatalf("channel post unanswered: %+v %v", out, err)
	}
	w.comp.err = nil
	post.Retry = true
	if out, err := w.b.ChannelPost(ctx, personal, post); err != nil || len(out) != 2 {
		t.Fatalf("channel retry: %+v %v", out, err)
	}
	page, _ := w.b.ChannelMessages(ctx, personal, wire.ChannelMessagesParams{ID: w.travel.ID})
	if len(page.Messages) != 2 {
		t.Fatalf("channel retry keeps the post once: %+v", page.Messages)
	}
}
