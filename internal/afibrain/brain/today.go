package brain

import (
	"context"
	"errors"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/home"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Today is afi.today.threads: topics.Service.Today as rows. Fyi counts the
// other open threads whose dot is gray (the "N for your info" fold);
// StillOpen is a row per thread with an aged Ask.
func (b *Brain) Today(ctx context.Context, scope ab.Scope) (wire.Today, error) {
	if err := checkScope(scope); err != nil {
		return wire.Today{}, err
	}
	k, err := b.kit(ctx, scope)
	if err != nil {
		return wire.Today{}, err
	}
	v, err := b.topics.Today(ctx, scope, k.now.In(k.loc))
	if err != nil {
		return wire.Today{}, err
	}
	out := wire.Today{NeedsYou: []wire.ThreadRow{}, Moving: []wire.ThreadRow{}, StillOpen: []wire.ThreadRow{}, FoldedToday: v.FoldedToday}
	listed := map[string]bool{}
	for _, t := range v.NeedsYou {
		out.NeedsYou = append(out.NeedsYou, k.row(t))
		listed[t.ID] = true
	}
	for _, t := range v.Moving {
		out.Moving = append(out.Moving, k.row(t))
		listed[t.ID] = true
	}
	for _, a := range v.StillOpen {
		if listed[a.Ask.TopicID] {
			continue
		}
		t, err := b.thread(ctx, scope, a.Ask.TopicID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return wire.Today{}, err
		}
		out.StillOpen = append(out.StillOpen, k.row(t))
		listed[t.ID] = true
	}
	open, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, States: store.OpenStates})
	if err != nil {
		return wire.Today{}, err
	}
	for _, t := range open {
		if dot, _ := k.homeDot(t); !listed[t.ID] && dot == home.DotGray {
			out.Fyi++
		}
	}
	return out, nil
}

// Memory is afi.brain.memory.list.
func (b *Brain) Memory(ctx context.Context, scope ab.Scope) (memory.MemoryView, error) {
	return memory.ListMemory(ctx, b.st, scope)
}

// MemoryEdit is afi.brain.memory.edit: the person's correction supersedes
// the fact.
func (b *Brain) MemoryEdit(ctx context.Context, scope ab.Scope, id, value string) (store.MemoryFact, error) {
	return b.st.EditFact(ctx, scope, id, value)
}

// MemoryForget is afi.brain.memory.forget: a hard delete with suppression.
func (b *Brain) MemoryForget(ctx context.Context, scope ab.Scope, id string) error {
	return b.st.ForgetFact(ctx, scope, id)
}

// Status is afi.brain.status: the model, the replay's virtual time in a
// replay, and the Meter's spend, cap, pings
// and backfill progress when a Meter is set (zeros otherwise).
func (b *Brain) Status(ctx context.Context, scope ab.Scope) (wire.Status, error) {
	if err := checkScope(scope); err != nil {
		return wire.Status{}, err
	}
	s := wire.Status{Model: b.model}
	if b.replay {
		at := b.now()
		s.ReplayAt = &at
	}
	meter := b.meterOf()
	if meter == nil {
		return s, nil
	}
	now := b.now()
	var err error
	if s.SpendTodayUSD, err = meter.SpentToday(ctx, scope, now); err != nil {
		return wire.Status{}, err
	}
	s.CapUSD = meter.CapUSD()
	if s.PingsToday, err = meter.PingsToday(ctx, scope, now); err != nil {
		return wire.Status{}, err
	}
	if s.Backfill, err = meter.LastBackfill(ctx, scope); err != nil {
		return wire.Status{}, err
	}
	return s, nil
}
