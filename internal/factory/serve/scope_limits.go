package serve

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// scopeMonth is how a UTC calendar month is written ("2026-12").
const scopeMonth = "2006-01"

var errProjectMonthlyCap = errors.New("This project has reached its monthly spending cap.")

// errProjectMonthlyCapAsk is a project that asks its owner at its limit and
// has not been told Keep going this month. It is errProjectMonthlyCap to
// every caller that stops paid work.
var errProjectMonthlyCapAsk error = projectCapAsk{}

type projectCapAsk struct{}

func (projectCapAsk) Error() string {
	return "This project has reached its monthly spending limit. Its owner decides whether paid work goes on."
}
func (projectCapAsk) Unwrap() error { return errProjectMonthlyCap }

func (h *Handler) readScopeLimitWrite(w http.ResponseWriter, r *http.Request, now time.Time, guarded bool) (change api.ScopeLimitPut, rev int, ok bool) {
	var body struct {
		Month           string          `json:"month"`
		LimitUSD        json.RawMessage `json:"limit_usd"`
		AlertThresholds *[]int          `json:"alert_thresholds"`
		AtCapBehavior   *string         `json:"at_cap_behavior"`
		ApprovePast     bool            `json:"approve_past_limit"`
	}
	if !h.decode(w, r, &body, false) {
		return change, 0, false
	}
	if guarded {
		rev, ok = h.ifMatch(w, r)
		if !ok {
			return change, 0, false
		}
		if body.Month != now.Format(scopeMonth) {
			h.fail(w, http.StatusPreconditionFailed, "read the cap for the current UTC month")
			return change, 0, false
		}
	}
	if json.Unmarshal(body.LimitUSD, &change.LimitUSD) != nil || !validScopeLimit(change.LimitUSD) || !guarded && change.LimitUSD == nil {
		h.fail(w, http.StatusUnprocessableEntity, "limit_usd must name a cap between 0 and 1000000, or null to clear a revisioned cap")
		return change, 0, false
	}
	if body.AlertThresholds != nil {
		previous := 0
		for _, level := range *body.AlertThresholds {
			if level <= previous || level > 100 {
				h.fail(w, http.StatusUnprocessableEntity, "alert_thresholds must be increasing percentages from 1 to 100")
				return change, 0, false
			}
			previous = level
		}
		if !guarded {
			h.fail(w, http.StatusUnprocessableEntity, "alert_thresholds require a revisioned cap")
			return change, 0, false
		}
	}
	if body.AtCapBehavior != nil && (!guarded || !factory.ValidAtCap(*body.AtCapBehavior)) {
		h.fail(w, http.StatusUnprocessableEntity, "at_cap_behavior must be one of "+strings.Join(factory.AtCapChoices, ", ")+", on a revisioned cap")
		return change, 0, false
	}
	change.LimitUSD = roundedScopeLimit(change.LimitUSD)
	change.AlertThresholds = body.AlertThresholds
	change.AtCapBehavior = body.AtCapBehavior
	change.ApprovePastLimit = body.ApprovePast
	return change, rev, true
}

// projectOnlyRefused refuses, on the organization's or a crew's limit, the
// fields only a project's limit keeps.
func (h *Handler) projectOnlyRefused(w http.ResponseWriter, change api.ScopeLimitPut) bool {
	if change.AtCapBehavior == nil && !change.ApprovePastLimit {
		return false
	}
	h.fail(w, http.StatusUnprocessableEntity, "at_cap_behavior and approve_past_limit are a project's")
	return true
}

func (h *Handler) scopeMonthOK(w http.ResponseWriter, r *http.Request, now time.Time) bool {
	if month := r.URL.Query().Get("month"); month != "" && month != now.Format(scopeMonth) {
		h.fail(w, http.StatusUnprocessableEntity, "only the current UTC month is available")
		return false
	}
	return true
}

func (h *Handler) projectScopeLimit(w http.ResponseWriter, r *http.Request) {
	ws, viewer, ok := h.findWorkstream(w, r)
	if !ok || h.spaceRefused(w, ws) {
		return
	}
	now := h.clock().UTC()
	if r.Method == http.MethodPut {
		if viewer.Agent != nil || !viewer.canWrite(ws) {
			h.fail(w, http.StatusForbidden, errWorkstreamNoWrite.Error())
			return
		}
		change, rev, ok := h.readScopeLimitWrite(w, r, now, true)
		if !ok {
			return
		}
		choice := ws.AtCapChoice()
		if change.AtCapBehavior != nil {
			choice = *change.AtCapBehavior
		}
		if change.ApprovePastLimit && choice != factory.AtCapAsk {
			h.fail(w, http.StatusUnprocessableEntity, "approve_past_limit is for a project that asks at its limit")
			return
		}
		_, saved, err := h.editPart(ws.ID, viewer, func(cur *factory.OrgWorkstream, _ factory.OrgWorkstreams) (bool, error) {
			if cur.Rev != rev {
				return false, errWorkstreamStale
			}
			cur.MonthlyLimitUSD = change.LimitUSD
			if change.AlertThresholds != nil {
				cur.MonthlyAlertThresholds = *change.AlertThresholds
			}
			if change.AtCapBehavior != nil {
				cur.AtCapBehavior = *change.AtCapBehavior
			}
			if change.ApprovePastLimit {
				cur.PastLimitApprovedMonth = now.Format(scopeMonth)
			}
			return true, nil
		})
		if h.workstreamRefused(w, err) {
			return
		}
		ws = saved
		h.recordWorkstream(r, ws.ID, "set monthly spending cap", "")
		h.publishWorkstreamPart(ws, api.PartSpend, "", h.orgActor(r), ws.Rev, false)
	} else if !h.scopeMonthOK(w, r, now) {
		return
	}
	if h.mode() != api.FactorySolo {
		items, err := h.readableJobs(r)
		if h.failed(w, err) {
			return
		}
		ws.Jobs = h.readableJobIDs(r, ws.Jobs, items)
	}
	split, err := h.projectMonthlySplit(ws, now)
	if h.failed(w, err) {
		return
	}
	// The parts are rounded first, so the receipt's spent_usd is exactly their sum.
	shown := api.ScopeSpendSplit{AgentUSD: roundCents(split.AgentUSD), ChatsUSD: roundCents(split.ChatsUSD), JobsUSD: roundCents(split.JobsUSD)}
	receipt := scopeLimitReceipt(now, ws.Rev, ws.MonthlyLimitUSD, shown.Total(), ws.MonthlyAlertThresholds)
	receipt.Split = &shown
	receipt.AtCapBehavior = ws.AtCapChoice()
	receipt.PastLimitApproved = ws.AtCapChoice() == factory.AtCapAsk && ws.PastLimitApprovedMonth == receipt.Month
	h.write(w, http.StatusOK, receipt)
}

func (h *Handler) projectMonthlySpend(ws factory.OrgWorkstream, now time.Time) (float64, error) {
	split, err := h.projectMonthlySplit(ws, now)
	return split.Total(), err
}

// projectMonthlySplit is the project's month as its agent's turns, its
// other receipts (chats) and its Factory jobs; together they are what
// counts against the project's monthly cap.
func (h *Handler) projectMonthlySplit(ws factory.OrgWorkstream, now time.Time) (api.ScopeSpendSplit, error) {
	st := h.config.Store
	var split api.ScopeSpendSplit
	receipts, err := st.ProjectMonthSpend(ws.ID, now)
	if err != nil {
		return split, err
	}
	agent, err := st.ProjectMonthAgentSpend(ws.ID, now)
	if err != nil {
		return split, err
	}
	split.AgentUSD, split.ChatsUSD = agent, math.Max(0, receipts-agent)
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	for _, id := range ws.Jobs {
		job, err := st.GetSaved(id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return split, err
		}
		usd, _ := factory.SpentIn(job, start, end)
		split.JobsUSD += usd
	}
	return split, nil
}

func (h *Handler) checkProjectMonthlyCap(id string, pending float64) error {
	if h.config.Store == nil {
		return nil
	}
	ws, found, err := h.config.Store.Workstream(id)
	if err != nil || !found {
		return err
	}
	// A team-owned project also answers to its team's monthly limit
	// (org_team_rules.go).
	if err := h.checkTeamMonthlyCap(ws, pending); err != nil {
		return err
	}
	if ws.MonthlyLimitUSD == nil {
		return nil
	}
	now := h.clock().UTC()
	if pending < *ws.MonthlyLimitUSD {
		spent, err := h.projectMonthlySpend(ws, now)
		if err != nil {
			return err
		}
		if spent+pending < *ws.MonthlyLimitUSD {
			return nil
		}
	}
	// At the limit: what the project chose for 100%.
	switch ws.AtCapChoice() {
	case factory.AtCapContinue:
		h.tellPastLimit(ws, now)
		return nil
	case factory.AtCapAsk:
		if ws.PastLimitApprovedMonth == now.Format(scopeMonth) {
			return nil
		}
		return errProjectMonthlyCapAsk
	}
	return errProjectMonthlyCap
}

// tellPastLimit tells everyone who can see ws, once a month per server run,
// that its paid work went on past its monthly limit: the project's spending
// changes, so a desk reading its receipt shows it past the limit.
func (h *Handler) tellPastLimit(ws factory.OrgWorkstream, now time.Time) {
	if _, told := h.pastLimitTold.LoadOrStore(ws.ID+"/"+now.Format(scopeMonth), true); told {
		return
	}
	_ = h.publishWorkstreamPart(ws, api.PartSpend, "", "", ws.Rev, false)
}

// approvePastLimit keeps that someone who can change ws said Keep going at
// its monthly limit, for the rest of this month. It is a no-op where the
// project does not ask at its limit or the viewer cannot change it.
func (h *Handler) approvePastLimit(r *http.Request, ws factory.OrgWorkstream, v Viewer) error {
	if ws.AtCapChoice() != factory.AtCapAsk || v.Agent != nil || isBotCall(r) || !v.canWrite(ws) {
		return nil
	}
	month := h.clock().UTC().Format(scopeMonth)
	_, saved, err := h.editPart(ws.ID, v, func(cur *factory.OrgWorkstream, _ factory.OrgWorkstreams) (bool, error) {
		if cur.AtCapChoice() != factory.AtCapAsk || cur.PastLimitApprovedMonth == month {
			return false, nil
		}
		cur.PastLimitApprovedMonth = month
		return true, nil
	})
	if err != nil || saved.PastLimitApprovedMonth != month {
		return err
	}
	h.recordWorkstream(r, ws.ID, "set monthly spending cap", "let paid work go past the limit this month")
	return h.publishWorkstreamPart(saved, api.PartSpend, "", h.orgActor(r), saved.Rev, false)
}

func (h *Handler) checkJobProjectMonthlyCap(job int) error {
	st := h.config.Store
	if st == nil {
		return nil
	}
	id, found, err := st.WorkstreamOfJob(job)
	if err != nil || !found {
		return err
	}
	return h.checkProjectMonthlyCap(id, 0)
}

func (h *Handler) projectSpendRefused(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errProjectMonthlyCap) || errors.Is(err, errTeamMonthlyCap) {
		h.fail(w, http.StatusPaymentRequired, err.Error())
	} else {
		h.fail(w, http.StatusServiceUnavailable, "The project spending cap could not be checked.")
	}
	return true
}
