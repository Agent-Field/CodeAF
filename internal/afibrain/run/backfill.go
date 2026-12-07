package run

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/home"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// HistorySource is an optional Source extension: the signals since a time,
// for first connect. A source without it is backfilled from a fresh poll
// (an empty cursor), which Gmail and Calendar answer with recent history.
// next "" leaves the source's cursor where it is.
type HistorySource interface {
	ab.Source
	History(ctx context.Context, since time.Time) (signals []ab.Signal, next string, err error)
}

// BackfillStale is how long an unfinished backfill row blocks another run;
// after it, the run is taken for crashed and resumed.
const BackfillStale = 30 * time.Minute

// quoteMargin is the prompt bytes a quote adds per signal for the candidate
// topics the real call will carry.
const quoteMargin = 1500

// Backfill runs first connect over days of history, once per source: a
// second call returns the stored result.
//
//  1. Fetch the history and ingest it (scope stamped here).
//  2. Run the free rules filter.
//  3. Quote the rest newest first, at the completer's rates, against the
//     backfill budget (an unknown price refuses the whole backfill before
//     anything is claimed or fetched); what the
//     budget cannot cover is marked skipped, never made up, and the result
//     records how many days were covered.
//  4. Triage and apply the covered signals oldest first, each at its own
//     time (store.WithAt), so facts, posts and Asks are as of then.
//  5. Earn channels over the window with the same rules as Step.
//  6. Sweep as of now.
//
// It never pings. Only a thread still open, needing you, whose latest
// signal is from the last BackfillHomeWithin gets one home row, at the end.
func (r *Runner) Backfill(ctx context.Context, scope ab.Scope, source string, days int, now time.Time) (wire.Backfill, error) {
	if !scope.Valid() {
		return wire.Backfill{}, ab.ErrScopeWall
	}
	if days <= 0 {
		days = DefaultBackfillDays
	}
	src := r.source(source)
	if src == nil {
		return wire.Backfill{}, fmt.Errorf("afibrain: no source %q", source)
	}
	if r.d.Completer == nil {
		return wire.Backfill{}, fmt.Errorf("afibrain: backfill: %w", triage.ErrUnpriced)
	}
	rates, err := triage.RatesOf(ctx, r.d.Completer)
	if err != nil {
		return wire.Backfill{}, fmt.Errorf("afibrain: backfill: %w", err)
	}
	st := r.d.Store
	row, claimed, err := st.ClaimBackfill(ctx, scope, src.Name(), now)
	switch {
	case err != nil:
		return wire.Backfill{}, err
	case row.FinishedAt != nil:
		return backfillView(row), nil
	case !claimed && now.Sub(row.StartedAt) < BackfillStale:
		return backfillView(row), nil // another run is at it
	}
	// A claimed row starts fresh; a stale unfinished one (a crash) resumes
	// with what is left of its budget, and the triaged signals stay done.
	since := now.Add(-time.Duration(days) * 24 * time.Hour)
	if err := r.history(ctx, scope, src, since); err != nil {
		return wire.Backfill{}, err
	}
	queue, err := st.UntriagedSignals(ctx, scope, src.Name(), time.Time{}, -1)
	if err != nil {
		return wire.Backfill{}, err
	}
	spentBefore, signalsBefore := row.SpendUSD, row.Signals
	budget := &fixedBudget{capUSD: max(0, r.d.BackfillUSD-spentBefore)}
	p := r.pass(scope, now, budget, true)
	var kept []ab.Signal
	for _, sig := range queue {
		switch {
		case sig.OccurredAt.Before(since) || sig.OccurredAt.After(now):
			if err := r.mark(ctx, scope, sig.ID, markSkipped, "outside_window"); err != nil {
				return wire.Backfill{}, err
			}
			continue
		}
		p.res.Signals++
		v, err := r.rules(ctx, scope, sig)
		if err != nil {
			return wire.Backfill{}, err
		}
		if v.Drop {
			p.res.Dropped++
			if err := r.mark(ctx, scope, sig.ID, markDropped, v.Reason); err != nil {
				return wire.Backfill{}, err
			}
			continue
		}
		kept = append(kept, sig)
	}
	covered, cutoff := quote(kept, budget.capUSD, rates)
	for _, sig := range kept[:len(kept)-covered] {
		if err := r.mark(ctx, scope, sig.ID, markSkipped, "backfill_budget"); err != nil {
			return wire.Backfill{}, err
		}
	}
	for _, sig := range kept[len(kept)-covered:] {
		// The clock rules run as of each signal, so a thread that had expired
		// by then is not matched again.
		if _, err := r.d.Topics.Sweep(store.WithAt(ctx, sig.OccurredAt), scope, sig.OccurredAt); err != nil {
			return wire.Backfill{}, err
		}
		if err := p.triage(ctx, sig, now); err != nil {
			return wire.Backfill{}, err
		}
		row.Signals, row.SpendUSD = signalsBefore+p.res.Signals, spentBefore+budget.Spent()
		if err := st.PutBackfill(ctx, row); err != nil { // progress, for LastBackfill and a resume
			return wire.Backfill{}, err
		}
		if p.over { // the quote was short: stop, and never leave history for Step
			if err := r.mark(ctx, scope, sig.ID, markSkipped, "backfill_budget"); err != nil {
				return wire.Backfill{}, err
			}
		}
	}
	at := store.WithAt(ctx, now)
	if err := p.earn(at, now); err != nil {
		return wire.Backfill{}, err
	}
	if _, err := r.d.Topics.Sweep(at, scope, now); err != nil {
		return wire.Backfill{}, err
	}
	if err := p.closingRows(at, now); err != nil {
		return wire.Backfill{}, err
	}
	row.Signals, row.SpendUSD = signalsBefore+p.res.Signals, spentBefore+budget.Spent()
	row.DaysCovered = days
	if covered < len(kept) && cutoff != nil {
		row.DaysCovered = int(math.Ceil(now.Sub(*cutoff).Hours() / 24))
	}
	row.FinishedAt = &now
	if err := st.PutBackfill(ctx, row); err != nil {
		return wire.Backfill{}, err
	}
	return backfillView(row), nil
}

func (r *Runner) source(name string) ab.Source {
	for _, s := range r.d.Sources {
		if s.Name() == strings.TrimSpace(name) {
			return s
		}
	}
	return nil
}

// history fetches and ingests the source's signals since a time.
func (r *Runner) history(ctx context.Context, scope ab.Scope, src ab.Source, since time.Time) error {
	var sigs []ab.Signal
	var next string
	var err error
	if h, ok := src.(HistorySource); ok {
		sigs, next, err = h.History(ctx, since)
	} else {
		sigs, next, err = src.Poll(ctx, "")
	}
	if err != nil {
		return fmt.Errorf("afibrain: history %s: %w", src.Name(), err)
	}
	if next == "" {
		if next, err = r.d.Store.Cursor(ctx, src.Name(), scope); err != nil {
			return err
		}
	}
	sort.SliceStable(sigs, func(i, j int) bool { return sigs[i].OccurredAt.Before(sigs[j].OccurredAt) })
	if sigs, err = r.noteCalendar(ctx, scope, sigs); err != nil {
		return err
	}
	_, err = r.d.Store.IngestBatch(ctx, scope, src.Name(), sigs, next)
	return err
}

// quote prices the kept signals newest first at rates (known: the caller
// read them with triage.RatesOf) and returns how many of the newest the
// budget covers, and the oldest covered signal's time when it does not cover
// them all.
func quote(kept []ab.Signal, budgetUSD float64, rates triage.Rates) (int, *time.Time) {
	total := 0.0
	for i := len(kept) - 1; i >= 0; i-- {
		req := triage.BuildRequest(kept[i], nil, nil)
		total += rates.Cost(triage.PromptBound(req)+quoteMargin, triage.MaxOutputTokens)
		if total > budgetUSD {
			if i == len(kept)-1 {
				return 0, &kept[i].OccurredAt
			}
			return len(kept) - 1 - i, &kept[i+1].OccurredAt
		}
	}
	return len(kept), nil
}

// closingRows posts one home row for each backfilled thread that is still
// open, needs you, and whose latest signal is recent.
func (p *pass) closingRows(ctx context.Context, now time.Time) error {
	ids := make([]string, 0, len(p.touched))
	for id, at := range p.touched {
		if now.Sub(at) <= BackfillHomeWithin {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return p.touched[ids[i]].Before(p.touched[ids[j]]) })
	for _, id := range ids {
		t, err := p.r.d.Store.GetTopic(ctx, p.scope, id)
		if err != nil {
			return err
		}
		if !t.State.Open() || !topics.NeedsYou(t) {
			continue
		}
		lead, err := p.leadIn(ctx, t, home.Change{NeedsYouNow: true}, "")
		if err != nil {
			return err
		}
		if _, err := p.r.d.Home.PostThreadRow(ctx, p.scope, id, lead, wire.GroupNeedsYou, now); err != nil {
			return err
		}
		p.res.HomeItems++
	}
	return nil
}
