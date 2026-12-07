package main

// ── codeaf app: A STANDING ORDER'S QUOTE (FL6b) ─────────────────────────────
//
// orders.estimate prices a workstream's order before its switch: the model it
// would run on is the one the clock assembles a run with (the person's default
// talk model, as v3ConfigFor reads it), priced from the catalog, until the
// workstream's own finished runs give an average. Nothing is spent or kept.

import (
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// orderPastRunsRead is how many recent runs of each order the quote reads.
const orderPastRunsRead = 20

// orderRunsWeekMost bounds the runs a week counted, so a rhythm of seconds
// cannot keep the count going.
const orderRunsWeekMost = 7 * 24 * 60

// orderPastRunUSD is what each finished, priced run of a workstream's orders
// cost.
func orderPastRunUSD(store *automation.Store, workstream string) []float64 {
	all, err := store.List()
	if err != nil {
		return nil
	}
	var out []float64
	for _, a := range all {
		if a.Workstream != workstream {
			continue
		}
		runs, err := store.Runs(a.ID, orderPastRunsRead)
		if err != nil {
			continue
		}
		for _, run := range runs {
			if run.Phase == automation.PhaseOver && run.USD > 0 {
				out = append(out, run.USD)
			}
		}
	}
	return out
}

// orderRunsWithin counts a schedule's runs from now until now+span.
func orderRunsWithin(s automation.Schedule, now time.Time, span time.Duration) int {
	end := now.Add(span)
	at, err := s.First(now)
	n := 0
	for err == nil && !at.IsZero() && !at.After(end) && n < orderRunsWeekMost {
		n++
		if !s.Repeats() {
			break
		}
		at, err = s.Next(at)
	}
	return n
}

// EstimateOrder quotes one run of a workstream's standing order.
func (b *appBackend) EstimateOrder(p appwire.OrderEstimateParams) (appwire.OrderEstimate, error) {
	// AN ORGANIZATION'S ORDER RUNS ON ITS SERVER'S AGENT, whose model and
	// spend this computer does not know.
	if (automation.Automation{Workstream: p.Workstream}).OrgWorkstream() {
		return appwire.OrderEstimate{}, appwire.Errorf(appwire.CodeBadScope, "%s", automation.LineOrgWorkstream)
	}
	now := b.now()
	runs := 0
	if p.When != "" {
		s, err := orderSchedule(p.When, now)
		if err != nil {
			return appwire.OrderEstimate{}, err
		}
		runs = orderRunsWithin(s, now, 7*24*time.Hour)
	}
	var past []float64
	if store, err := b.ordersOf(); err == nil {
		past = orderPastRunUSD(store, p.Workstream)
	}
	model := appwire.Model{ID: appDefaultModel()}
	if rows, _, err := b.modelRows(); err == nil {
		if i := slices.IndexFunc(rows, func(m appwire.Model) bool { return m.ID == model.ID }); i >= 0 {
			model = rows[i]
		}
	}
	return appwire.OrderEstimateFrom(model, p.Does, past, runs, p.BudgetPerRunUSD)
}
