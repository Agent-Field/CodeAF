package serve

import (
	"errors"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
)

var errCrewMonthlyCap = errors.New("This crew has reached its monthly spending cap.")

func (h *Handler) crewScopeLimit(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.agentCaller(w, r)
	if !ok {
		return
	}
	agents, err := h.config.Store.OrgAgents()
	if h.failed(w, err) {
		return
	}
	id := r.PathValue("agent")
	crew, found := agents[id]
	if !found || crew.Helper == "" || factory.NormalizeHandle(crew.Owner) != viewer.Handle {
		h.fail(w, http.StatusNotFound, errAgentGone.Error())
		return
	}
	now := h.clock().UTC()
	if r.Method == http.MethodPut {
		if viewer.Agent != nil {
			h.fail(w, http.StatusForbidden, errAgentNotYours.Error())
			return
		}
		change, rev, ok := h.readScopeLimitWrite(w, r, now, true)
		if !ok {
			return
		}
		if change.AtCapBehavior != nil {
			h.fail(w, http.StatusUnprocessableEntity, "at_cap_behavior is a project's choice")
			return
		}
		saved, err := h.config.Store.EditOrgAgents(func(all factory.OrgAgents) error {
			current, found := all[id]
			if !found || current.Helper == "" || factory.NormalizeHandle(current.Owner) != viewer.Handle {
				return errAgentGone
			}
			if current.MonthlyLimitRev != rev {
				return errScopeLimitStale
			}
			current.MonthlyLimitRev++
			current.MonthlyLimitUSD = change.LimitUSD
			if change.AlertThresholds != nil {
				current.MonthlyAlertThresholds = *change.AlertThresholds
			}
			all[id] = current
			return nil
		})
		if errors.Is(err, errScopeLimitStale) {
			h.fail(w, http.StatusPreconditionFailed, err.Error())
			return
		}
		if errors.Is(err, errAgentGone) {
			h.fail(w, http.StatusNotFound, err.Error())
			return
		}
		if h.failed(w, err) {
			return
		}
		crew = saved[id]
	} else if !h.scopeMonthOK(w, r, now) {
		return
	}
	spent, err := h.config.Store.CrewMonthSpend(id, now)
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, scopeLimitReceipt(now, crew.MonthlyLimitRev, crew.MonthlyLimitUSD, spent, crew.MonthlyAlertThresholds))
}

func crewForPersona(persona *AgentPersona) string {
	if persona != nil && persona.Helper != "" {
		return persona.ID
	}
	return ""
}

func (h *Handler) checkCrewMonthlyCap(id string, pending float64) error {
	if id == "" {
		return nil
	}
	agents, err := h.config.Store.OrgAgents()
	if err != nil {
		return err
	}
	limit := agents[id].MonthlyLimitUSD
	if limit == nil {
		return nil
	}
	if pending >= *limit {
		return errCrewMonthlyCap
	}
	spent, err := h.config.Store.CrewMonthSpend(id, h.clock().UTC())
	if err == nil && spent+pending >= *limit {
		return errCrewMonthlyCap
	}
	return err
}

func (h *Handler) crewSpendRefused(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errCrewMonthlyCap) {
		h.fail(w, http.StatusPaymentRequired, err.Error())
	} else {
		h.fail(w, http.StatusServiceUnavailable, "The crew spending cap could not be checked.")
	}
	return true
}
