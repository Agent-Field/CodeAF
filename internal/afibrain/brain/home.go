package brain

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/home"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Home rundown groups beyond the desk's needs_you.
const (
	GroupMoving = "moving"
	GroupFyi    = "fyi"
)

func validHomeGroup(g string) bool {
	switch g {
	case "", wire.GroupNeedsYou, GroupMoving, GroupFyi:
		return true
	}
	return false
}

func homeItem(it store.HomeItem) wire.HomeItem {
	thread := it.TopicID
	if thread == "" {
		thread = it.QuotedTopicID
	}
	return wire.HomeItem{Seq: it.Seq, At: it.At, Type: it.Type, Author: it.Author, Text: it.Text, LeadIn: it.LeadIn,
		ThreadID: thread, Group: it.Group}
}

// HomeItems is afi.home.items: one page of the home chat by seq, the live
// rows of every thread it points at, and the needs-you count.
func (b *Brain) HomeItems(ctx context.Context, scope ab.Scope, p wire.HomeItemsParams) (wire.HomePage, error) {
	if err := checkScope(scope); err != nil {
		return wire.HomePage{}, err
	}
	chat, err := b.st.HomeChat(ctx, scope)
	if err != nil {
		return wire.HomePage{}, err
	}
	items, err := b.st.HomeItems(ctx, scope, chat.ID, p.AfterSeq, p.BeforeSeq, p.Limit)
	if err != nil {
		return wire.HomePage{}, err
	}
	k, err := b.kit(ctx, scope)
	if err != nil {
		return wire.HomePage{}, err
	}
	page := wire.HomePage{ChatID: chat.ID, Items: make([]wire.HomeItem, 0, len(items)), Rows: map[string]wire.ThreadRow{}}
	for _, it := range items {
		wi := homeItem(it)
		page.Items = append(page.Items, wi)
		if wi.ThreadID == "" {
			continue
		}
		if _, ok := page.Rows[wi.ThreadID]; ok {
			continue
		}
		t, err := b.thread(ctx, scope, wi.ThreadID)
		if errors.Is(err, store.ErrNotFound) {
			continue // forgotten since; the item stays a dead reference
		}
		if err != nil {
			return wire.HomePage{}, err
		}
		page.Rows[t.ID] = k.row(t)
	}
	open, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
	if err != nil {
		return wire.HomePage{}, err
	}
	for _, t := range open {
		if home.DeskGroup(t, Working(t)) == home.GroupNeedsYou {
			page.NeedsYou++
		}
	}
	return page, nil
}

// HomeSend is afi.home.send. A message quoting a thread is also posted on
// that thread and answered in its context (the thread counts as discussed
// from then on); otherwise Afi answers as general chat from memory only.
func (b *Brain) HomeSend(ctx context.Context, scope ab.Scope, p wire.HomeSendParams) ([]wire.HomeItem, error) {
	if err := checkScope(scope); err != nil {
		return nil, err
	}
	text := strings.TrimSpace(p.Text)
	if text == "" {
		return nil, fmt.Errorf("afibrain: a message is empty")
	}
	var quoted *ab.Topic
	if id := strings.TrimSpace(p.QuotedThreadID); id != "" {
		t, err := b.thread(ctx, scope, id)
		if err != nil {
			return nil, err
		}
		quoted = &t
	}
	chat, err := b.st.HomeChat(ctx, scope)
	if err != nil {
		return nil, err
	}
	in := store.HomeItem{Type: wire.HomeMessage, Author: ab.AuthorMe, Text: text}
	if quoted != nil {
		in.QuotedTopicID = quoted.ID
	}
	mine, err := b.st.AppendHomeItem(ctx, scope, chat.ID, in)
	if err != nil {
		return nil, err
	}
	var answer string
	if quoted != nil {
		if _, err := b.st.AppendPost(ctx, scope, messagePost(quoted.ID, ab.AuthorMe, text)); err != nil {
			return nil, err
		}
		if answer, err = b.answerThread(ctx, scope, *quoted, text); err != nil {
			return nil, err
		}
		if _, err := b.st.AppendPost(ctx, scope, messagePost(quoted.ID, ab.AuthorAfi, answer)); err != nil {
			return nil, err
		}
		if err := b.st.SetLiveCard(ctx, scope, chat.ID, quoted.ID, 0, true); err != nil {
			return nil, err
		}
	} else if answer, err = b.answerGeneral(ctx, scope, text); err != nil {
		return nil, err
	}
	out := store.HomeItem{Type: wire.HomeMessage, Author: ab.AuthorAfi, Text: answer, QuotedTopicID: in.QuotedTopicID}
	afi, err := b.st.AppendHomeItem(ctx, scope, chat.ID, out)
	if err != nil {
		return nil, err
	}
	return []wire.HomeItem{homeItem(mine), homeItem(afi)}, nil
}

// WhatsNew is afi.home.whats_new: one spoken rundown of the threads changed
// since the last rundown (current titles only, home.Rundown), then a live
// row per thread that needs you or is moving (for-your-info ones are only
// counted), each re-anchored. Then the threads and the chat are marked seen.
func (b *Brain) WhatsNew(ctx context.Context, scope ab.Scope) ([]wire.HomeItem, error) {
	if err := checkScope(scope); err != nil {
		return nil, err
	}
	chat, err := b.st.HomeChat(ctx, scope)
	if err != nil {
		return nil, err
	}
	all, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, AllFacts: true})
	if err != nil {
		return nil, err
	}
	k, err := b.kit(ctx, scope)
	if err != nil {
		return nil, err
	}
	var changed []ab.Topic
	var rows []home.RowInput
	for _, t := range all {
		if chat.SeenAt != nil && !t.UpdatedAt.After(*chat.SeenAt) {
			continue
		}
		changed = append(changed, t)
		r := home.NewRow(t, Working(t), k.now)
		r.Dot, _ = k.homeDot(t)
		rows = append(rows, r)
	}
	text := briefLine(rows)
	rundown, err := b.st.AppendHomeItem(ctx, scope, chat.ID, store.HomeItem{Type: wire.HomeRundown, Author: ab.AuthorAfi, Text: text})
	if err != nil {
		return nil, err
	}
	out := []wire.HomeItem{homeItem(rundown)}
	last := rundown.Seq
	needs, moving, _ := home.Group(rows)
	for _, g := range []struct {
		group string
		ids   []string
	}{{wire.GroupNeedsYou, needs}, {GroupMoving, moving}} {
		for _, id := range g.ids {
			it, err := b.PostThreadRow(ctx, scope, id, "", g.group, k.now)
			if err != nil {
				return nil, err
			}
			out = append(out, it)
			last = it.Seq
		}
	}
	for _, t := range changed {
		if err := b.st.MarkSeen(ctx, scope, t.ID, allSeen); err != nil {
			return nil, err
		}
	}
	if err := b.st.SetHomeSeen(ctx, scope, chat.ID, last, k.now); err != nil {
		return nil, err
	}
	return out, nil
}

// briefLine is the rundown, checked as a Brief (voice.LintProse); if it
// ever fails, the counts alone are said.
func briefLine(rows []home.RowInput) string {
	text := home.Rundown(rows)
	var stale []string
	for _, r := range rows {
		stale = append(stale, r.Superseded...)
	}
	if len(voice.LintProse(text, voice.Brief, voice.ProseContext{Superseded: stale})) == 0 {
		return text
	}
	needs, moving, fyi := home.Group(rows)
	return fmt.Sprintf("%d need you, %d moving, %d for your info.", len(needs), len(moving), fyi)
}

// PostThreadRow re-anchors a thread's live row in the home chat: an earlier
// live row becomes a stub in place, the new row is appended and the live
// card points at it. A lead-in that would speak a superseded value is
// replaced by home.LeadIn.
func (b *Brain) PostThreadRow(ctx context.Context, scope ab.Scope, threadID, leadIn, group string, at time.Time) (wire.HomeItem, error) {
	if !validHomeGroup(group) {
		return wire.HomeItem{}, fmt.Errorf("afibrain: unknown home group %q", group)
	}
	t, err := b.thread(ctx, scope, threadID)
	if err != nil {
		return wire.HomeItem{}, err
	}
	if leadIn = strings.TrimSpace(leadIn); leadIn != "" {
		hist, err := b.st.FactHistory(ctx, scope, t.ID)
		if err != nil {
			return wire.HomeItem{}, err
		}
		if len(voice.LintReply(leadIn, supersededValues(hist), false)) > 0 {
			full := t
			full.Facts = hist
			leadIn = home.LeadIn(full, home.Change{NeedsYouNow: group == wire.GroupNeedsYou})
		}
	}
	chat, err := b.st.HomeChat(ctx, scope)
	if err != nil {
		return wire.HomeItem{}, err
	}
	var existing *home.LiveCard
	card, err := b.st.LiveCard(ctx, scope, chat.ID, t.ID)
	switch {
	case err == nil && card.Seq > 0:
		existing = &home.LiveCard{ThreadID: t.ID, Seq: card.Seq}
	case err != nil && !errors.Is(err, store.ErrNotFound):
		return wire.HomeItem{}, err
	}
	plan := home.Reanchor(existing, t.ID)
	it, err := b.st.AnchorThreadRow(ctx, scope, chat.ID, plan.StubSeq, t.Title+" · moved down",
		store.HomeItem{Type: wire.HomeThreadRow, Author: ab.AuthorAfi, LeadIn: leadIn, TopicID: t.ID, Group: group, At: at})
	if err != nil {
		return wire.HomeItem{}, err
	}
	return homeItem(it), nil
}
