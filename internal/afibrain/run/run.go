// Package run turns signals into threads on the clock (wire.Runner) and
// reports spend, pings and backfill progress (wire.Meter).
//
// One Step, per source: read the cursor, poll, ingest (scope is stamped
// here), then for every untriaged signal run the free rules, triage within
// the day's budget, place the thread in a channel, apply it to its Topic,
// and let the home gate decide whether it enters the home chat (and,
// rarely, pings). After the sources: channel earning, then the sweep.
// A replayed poll changes nothing: ingest is idempotent and a signal is
// triaged once.
//
// Design: AFI-ARCHITECTURE.md §1 (option C, first connect), §2, §3, §5.
package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/policy"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Defaults.
const (
	// DefaultCapUSD is the brain's daily model budget for Step.
	DefaultCapUSD = 0.25
	// DefaultBackfillUSD is the whole first-connect backfill's budget.
	DefaultBackfillUSD = 0.50
	// DefaultBackfillDays is how far back first connect reads.
	DefaultBackfillDays = 30
	// RetryWindow is how old an untriaged signal may be and still be retried.
	RetryWindow = 3 * 24 * time.Hour
	// BackfillHomeWithin: a backfilled thread older than this never posts a home row.
	BackfillHomeWithin = 3 * 24 * time.Hour
)

// Deps is what the runner works with. Store, Topics, Sources, Completer and
// Home are required; the rest have defaults.
type Deps struct {
	Store     *store.Store
	Topics    *topics.Service
	Registry  *ab.Registry
	Sources   []ab.Source
	Completer triage.Completer
	Home      wire.HomeWriter
	// Now is the clock (Step and Backfill take now explicitly; Meter uses it
	// nowhere). Default time.Now.
	Now func() time.Time
	// Loc is the person's zone: budget days, quiet hours and "same day".
	Loc *time.Location
	// CapUSD is the daily model budget (default DefaultCapUSD).
	CapUSD float64
	// BackfillUSD is the backfill's whole budget (default DefaultBackfillUSD).
	BackfillUSD float64
	// QuietHours default to policy.DefaultQuietHours.
	QuietHours policy.Window
	// Moments are the natural moments of a day (brief, end of day).
	Moments []time.Time
	// InFocus reports focus or meeting time; nil means never.
	InFocus func(now time.Time) bool
	// Ping delivers a ping for a thread (the host's notification); nil only counts it.
	Ping func(ctx context.Context, scope ab.Scope, threadID, leadIn string) error
}

// Runner implements wire.Runner and wire.Meter.
type Runner struct {
	d Deps
}

var (
	_ wire.Runner = (*Runner)(nil)
	_ wire.Meter  = (*Runner)(nil)
)

// New makes a runner.
func New(d Deps) *Runner {
	if d.Registry == nil {
		d.Registry = ab.Default
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Loc == nil {
		d.Loc = time.Local
	}
	if d.CapUSD <= 0 {
		d.CapUSD = DefaultCapUSD
	}
	if d.BackfillUSD <= 0 {
		d.BackfillUSD = DefaultBackfillUSD
	}
	if d.QuietHours == (policy.Window{}) {
		d.QuietHours = policy.DefaultQuietHours
	}
	return &Runner{d: d}
}

// Triage marks stored on a signal that never reached the model.
const (
	markDropped    = "dropped"
	markSkipped    = "skipped"
	markUnreadable = "unreadable"
)

// Step polls every source once and runs the pipeline. See the package doc.
func (r *Runner) Step(ctx context.Context, scope ab.Scope, now time.Time) (wire.StepResult, error) {
	var res wire.StepResult
	if !scope.Valid() {
		return res, ab.ErrScopeWall
	}
	now = now.In(r.d.Loc) // "today" and the step lookahead are the person's days
	ctx = store.WithAt(ctx, now)
	p := r.pass(scope, now, r.dayBudget(now), false)
	for _, src := range r.d.Sources {
		if err := r.poll(ctx, scope, src); err != nil {
			return res, err
		}
		queue, err := r.d.Store.UntriagedSignals(ctx, scope, src.Name(), now.Add(-RetryWindow), 0)
		if err != nil {
			return res, err
		}
		for _, sig := range queue {
			if err := p.signal(ctx, sig, now); err != nil {
				return p.res, err
			}
		}
	}
	if err := p.earn(ctx, now); err != nil {
		return p.res, err
	}
	if _, err := r.d.Topics.Sweep(ctx, scope, now); err != nil {
		return p.res, err
	}
	return p.res, nil
}

// poll reads the cursor, polls and ingests one batch. Calendar signals are
// stamped with whether their attendees changed against the previous version
// of the same event, so the rules can drop echoes of your own edits.
func (r *Runner) poll(ctx context.Context, scope ab.Scope, src ab.Source) error {
	cursor, err := r.d.Store.Cursor(ctx, src.Name(), scope)
	if err != nil {
		return err
	}
	sigs, next, err := src.Poll(ctx, cursor)
	if err != nil {
		return fmt.Errorf("afibrain: poll %s: %w", src.Name(), err)
	}
	sigs, err = r.noteCalendar(ctx, scope, sigs)
	if err != nil {
		return err
	}
	_, err = r.d.Store.IngestBatch(ctx, scope, src.Name(), sigs, next)
	return err
}

func (r *Runner) noteCalendar(ctx context.Context, scope ab.Scope, sigs []ab.Signal) ([]ab.Signal, error) {
	last := map[string]ab.Signal{}
	out := make([]ab.Signal, len(sigs))
	for i, sig := range sigs {
		out[i] = sig
		if sig.Source != ab.SourceCalendar || sig.ThreadKey == "" {
			continue
		}
		prev, ok := last[sig.ThreadKey]
		if !ok {
			seen, err := r.d.Store.SignalsByThread(ctx, scope, sig.ThreadKey)
			if err != nil {
				return nil, err
			}
			for j := len(seen) - 1; j >= 0; j-- {
				if seen[j].IdemKey() != sig.IdemKey() {
					prev, ok = seen[j], true
					break
				}
			}
		}
		var pp *ab.Signal
		if ok {
			pp = &prev
		}
		out[i] = triage.NoteCalendarChange(pp, sig)
		last[sig.ThreadKey] = out[i]
	}
	return out, nil
}

// mark records a non-model triage mark.
func (r *Runner) mark(ctx context.Context, scope ab.Scope, id, key, value string) error {
	return r.d.Store.MarkSignal(ctx, scope, id, map[string]string{key: value})
}

// day is the budget day of now in the person's zone.
func (r *Runner) day(now time.Time) string { return now.In(r.d.Loc).Format("2006-01-02") }

// triageJSON is what a triaged signal stores: the disposed proposal.
func triageJSON(d triage.Disposed) json.RawMessage {
	raw, err := json.Marshal(d)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

func isOverBudget(err error) bool { return errors.Is(err, triage.ErrOverBudget) }
