package serve

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// errSpendingMoved refuses a write whose reader's copy is no longer what the
// factory keeps.
var errSpendingMoved = errors.New("the factory's spending settings changed since they were read")

// spending answers and changes the factory's spending defaults
// ([factory.Spending]): GET for anyone who may read this factory, PATCH for
// its operator only, because a default binds every repository and every
// person's work on it. On a solo factory the one person is its operator.
//
// A PATCH changes only the fields it sends and answers what was saved. One
// that sends `expect` is refused with 409 when the values changed after the
// writer read them. Every refusal before the save carries the phase marker
// (phase.go), so a client knows it changed nothing.
func (h *Handler) spending(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	if r.Method == http.MethodGet {
		saved, err := h.config.Store.Spending()
		if h.failed(w, err) {
			return
		}
		if len(saved.RepoDailyAlertPct) > 0 {
			saved.AlertsToday, _ = h.config.Store.SpendAlerts(h.clock().UTC().Format(time.DateOnly))
		}
		named := slices.Concat(slices.Collect(maps.Keys(saved.RepoDailyCapsUSD)), slices.Collect(maps.Keys(saved.RepoModels)), slices.Collect(maps.Keys(saved.RepoDailyAlertPct)))
		if len(named) > 0 && !h.isOperator(r) {
			if allow, filter := h.repoAccess(r, named); filter {
				maps.DeleteFunc(saved.RepoDailyCapsUSD, func(repo string, _ float64) bool { return !allow[repo] })
				maps.DeleteFunc(saved.RepoModels, func(repo string, _ string) bool { return !allow[repo] })
				maps.DeleteFunc(saved.RepoDailyAlertPct, func(repo string, _ int) bool { return !allow[repo] })
				saved.AlertsToday = slices.DeleteFunc(saved.AlertsToday, func(a factory.SpendAlert) bool { return !allow[a.Repo] })
			}
			if h.authFailed(w, r) {
				return
			}
		}
		// The week's spend, each capped repository's spend today and today's
		// alerts (which carry that spend) count every payer's jobs: the
		// organization's spend readers' only (spend_readers.go). A member
		// reads the policy alone.
		orgSpend := h.readsOrgSpend(r)
		if !orgSpend {
			saved.AlertsToday = nil
		}
		out := api.SpendingRead{Spending: saved}
		if orgSpend {
			if weekly, _, err := h.periodSpent(); err == nil {
				out.WeekSpentUSD = &weekly
			}
		}
		if orgSpend && len(saved.RepoDailyCapsUSD) > 0 {
			_, daily, err := h.periodSpent()
			if h.failed(w, err) {
				return
			}
			out.RepoDailySpentUSD = map[string]float64{}
			for repo := range saved.RepoDailyCapsUSD {
				out.RepoDailySpentUSD[repo] = daily[repo]
			}
		}
		h.write(w, 200, out)
		return
	}
	if !h.requireOperator(w, r) {
		return
	}
	var body api.SpendingPatch
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Empty() {
		h.fail(w, http.StatusUnprocessableEntity, "name a spending field to change")
		return
	}
	if body.ChangesPeriodCaps() && body.Expect == nil {
		h.fail(w, http.StatusUnprocessableEntity, "changing a spending limit requires expect from the last spending read")
		return
	}
	// Every field the patch sends is checked before the lock: the values the
	// factory keeps already passed the same check.
	if err := checkSpendingPatch(body); err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := h.checkOrgSpendingModels(r.Context(), &body); err != nil {
		h.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	clearPhase(w)
	var alertsRefused error
	saved, err := h.config.Store.ChangeSpending(func(cur *factory.Spending) error {
		if body.Expect != nil && (!body.Expect.SameDefaults(*cur) || body.ChangesPeriodCaps() && !body.Expect.SamePeriodCaps(*cur)) {
			return errSpendingMoved
		}
		next, err := body.Apply(*cur)
		if err == nil {
			if alertsRefused = next.AlertsCapped(); alertsRefused != nil {
				return alertsRefused
			}
		}
		*cur = next
		return err
	})
	if alertsRefused != nil && errors.Is(err, alertsRefused) {
		w.Header().Set(api.PhaseHeader, api.PhasePreMutation)
		h.fail(w, http.StatusUnprocessableEntity, alertsRefused.Error())
		return
	}
	if errors.Is(err, errSpendingMoved) {
		// Refused before anything was written: again a proven no-write.
		w.Header().Set(api.PhaseHeader, api.PhasePreMutation)
		h.fail(w, http.StatusConflict, errSpendingMoved.Error()+"; read them again, then make the change")
		return
	}
	if h.failed(w, err) {
		return
	}
	h.recordOrg(r, record.SpendingChanged, "changed spending defaults", orgObjectFactory, "")
	h.write(w, 200, saved)
}

// checkSpendingPatch refuses a patch whose own fields the factory would not
// keep, whatever it keeps now.
func checkSpendingPatch(body api.SpendingPatch) error {
	next, err := body.Apply(factory.Spending{})
	if err != nil {
		return err
	}
	return next.Check()
}
