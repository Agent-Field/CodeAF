package run

import (
	"context"
	"errors"
	"sync"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// dayBudget is the daily model budget, kept in the store's budget table:
// spend is reserved before a call and settled at its actual cost.
type dayBudget struct {
	st     *store.Store
	day    string
	capUSD float64
}

func (r *Runner) dayBudget(now time.Time) triage.Budget {
	return dayBudget{st: r.d.Store, day: r.day(now), capUSD: r.d.CapUSD}
}

func (b dayBudget) Reserve(ctx context.Context, scope ab.Scope, usd float64) (func(float64), error) {
	if err := b.st.ReserveSpend(ctx, scope, b.day, usd, b.capUSD); err != nil {
		return nil, err
	}
	return func(actual float64) {
		// triage.Budget's release has no error path. A failed settle leaves
		// the reservation (an estimate at the route's rates, never below the actual
		// cost) on the day, which errs on the side of spending less.
		_ = b.st.SettleSpend(context.WithoutCancel(ctx), scope, b.day, actual-usd)
	}, nil
}

// fixedBudget is a whole-run budget (the backfill's), held in memory and
// written to the backfills row as it goes.
type fixedBudget struct {
	mu sync.Mutex
	// capUSD is what is left of the backfill's budget when this run started.
	capUSD float64
	spent  float64
}

func (b *fixedBudget) Reserve(_ context.Context, _ ab.Scope, usd float64) (func(float64), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.spent+usd > b.capUSD+1e-12 {
		return nil, store.ErrBudgetSpent
	}
	b.spent += usd
	return func(actual float64) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.spent += actual - usd
		if b.spent < 0 {
			b.spent = 0
		}
	}, nil
}

func (b *fixedBudget) Spent() float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.spent
}

// SpentToday is the day's model spend in scope (the person's local day).
func (r *Runner) SpentToday(ctx context.Context, scope ab.Scope, now time.Time) (float64, error) {
	if !scope.Valid() {
		return 0, ab.ErrScopeWall
	}
	return r.d.Store.SpendOn(ctx, scope, r.day(now))
}

// CapUSD is the daily cap.
func (r *Runner) CapUSD() float64 { return r.d.CapUSD }

// PingsToday is how many pings the day has taken in scope.
func (r *Runner) PingsToday(ctx context.Context, scope ab.Scope, now time.Time) (int, error) {
	if !scope.Valid() {
		return 0, ab.ErrScopeWall
	}
	return r.d.Store.PingsOn(ctx, scope, r.day(now))
}

// LastBackfill is the scope's most recent first-connect backfill, or nil.
func (r *Runner) LastBackfill(ctx context.Context, scope ab.Scope) (*wire.Backfill, error) {
	if !scope.Valid() {
		return nil, ab.ErrScopeWall
	}
	row, err := r.d.Store.LatestBackfill(ctx, scope)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b := backfillView(row)
	return &b, nil
}

func backfillView(row store.BackfillRow) wire.Backfill {
	return wire.Backfill{Source: row.Source, DaysCovered: row.DaysCovered, Signals: row.Signals, SpendUSD: row.SpendUSD, Done: row.FinishedAt != nil}
}
