package brain

import (
	"context"
	"fmt"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Threads is afi.threads.list: the scope's threads (or one channel's) in
// desk order. Open threads always; terminal ones not yet archived only with
// IncludeDone or when States names their state. States narrows to those
// Topic states.
func (b *Brain) Threads(ctx context.Context, scope ab.Scope, p wire.ThreadsListParams) ([]wire.ThreadRow, error) {
	if err := checkScope(scope); err != nil {
		return nil, err
	}
	if p.Channel != "" {
		if _, err := b.channel(ctx, scope, p.Channel); err != nil {
			return nil, err
		}
	}
	want := map[ab.TopicState]bool{}
	for _, s := range p.States {
		st := ab.TopicState(s)
		if !st.Known() {
			return nil, fmt.Errorf("afibrain: unknown thread state %q", s)
		}
		want[st] = true
	}
	ts, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, CollectionID: p.Channel})
	if err != nil {
		return nil, err
	}
	var keep []ab.Topic
	for _, t := range ts {
		if len(want) > 0 && !want[t.State] {
			continue
		}
		if !t.State.Open() && !p.IncludeDone && !want[t.State] {
			continue
		}
		keep = append(keep, t)
	}
	k, err := b.kit(ctx, scope)
	if err != nil {
		return nil, err
	}
	return k.rows(keep), nil
}

// Thread is afi.thread.get. The thread carries current facts only; History
// holds every fact including superseded ones, and the typed body lists each
// slot's current value with its superseded values (oldest first) for the
// history fold.
func (b *Brain) Thread(ctx context.Context, scope ab.Scope, id string) (wire.ThreadView, error) {
	t, err := b.thread(ctx, scope, id)
	if err != nil {
		return wire.ThreadView{}, err
	}
	hist, err := b.st.FactHistory(ctx, scope, id)
	if err != nil {
		return wire.ThreadView{}, err
	}
	posts, err := b.st.Posts(ctx, scope, id, 0, 0)
	if err != nil {
		return wire.ThreadView{}, err
	}
	asks, err := b.st.AsksOf(ctx, scope, id)
	if err != nil {
		return wire.ThreadView{}, err
	}
	k, err := b.kit(ctx, scope)
	if err != nil {
		return wire.ThreadView{}, err
	}
	v := wire.ThreadView{
		Thread:  t,
		Row:     k.row(t),
		Now:     wire.Now{Status: store.ComposeStatus(t), Next: t.Next},
		Posts:   append([]ab.Post{}, posts...),
		Asks:    append([]store.Ask{}, asks...),
		History: append([]ab.Fact{}, hist...),
		Body:    wire.Body{Kind: t.Kind, Slots: slotViews(hist)},
	}
	if v.Now.Status == nil {
		v.Now.Status = []ab.Segment{}
	}
	return v, nil
}

// slotViews is each slot's current value and its superseded values, oldest
// first, from the fact history (which is in the order Afi learned them).
// A value that came back (A → B → A) is current, so it is not listed as was.
func slotViews(hist []ab.Fact) map[string]wire.SlotView {
	out := map[string]wire.SlotView{}
	for _, f := range hist {
		if f.Slot != "" && f.Current() {
			out[f.Slot] = wire.SlotView{Value: f.Value}
		}
	}
	for _, f := range hist {
		if f.Slot == "" || f.Current() {
			continue
		}
		v := out[f.Slot]
		if f.Value == v.Value || contains(v.Was, f.Value) {
			continue
		}
		v.Was = append(v.Was, f.Value)
		out[f.Slot] = v
	}
	return out
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}
