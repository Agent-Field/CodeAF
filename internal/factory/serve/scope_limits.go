package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var errProjectMonthlyCap = errors.New("This project has reached its monthly spending cap.")

func (h *Handler) readScopeLimitWrite(w http.ResponseWriter, r *http.Request, now time.Time, guarded bool) (limit *float64, rev int, ok bool) {
	var body struct {
		Month    string          `json:"month"`
		LimitUSD json.RawMessage `json:"limit_usd"`
	}
	if !h.decode(w, r, &body, false) {
		return nil, 0, false
	}
	if guarded {
		rev, ok = h.ifMatch(w, r)
		if !ok {
			return nil, 0, false
		}
		if body.Month != now.Format("2006-01") {
			h.fail(w, http.StatusPreconditionFailed, "read the cap for the current UTC month")
			return nil, 0, false
		}
	}
	if json.Unmarshal(body.LimitUSD, &limit) != nil || !validScopeLimit(limit) || !guarded && limit == nil {
		h.fail(w, http.StatusUnprocessableEntity, "limit_usd must name a cap between 0 and 1000000, or null to clear a revisioned cap")
		return nil, 0, false
	}
	return roundedScopeLimit(limit), rev, true
}

func (h *Handler) scopeMonthOK(w http.ResponseWriter, r *http.Request, now time.Time) bool {
	if month := r.URL.Query().Get("month"); month != "" && month != now.Format("2006-01") {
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
		limit, rev, ok := h.readScopeLimitWrite(w, r, now, true)
		if !ok {
			return
		}
		_, saved, err := h.editPart(ws.ID, viewer, func(cur *factory.OrgWorkstream, _ factory.OrgWorkstreams) (bool, error) {
			if cur.Rev != rev {
				return false, errWorkstreamStale
			}
			cur.MonthlyLimitUSD = limit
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
	spent, err := h.projectMonthlySpend(ws, now)
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, scopeLimitReceipt(now, ws.Rev, ws.MonthlyLimitUSD, spent))
}

func (h *Handler) projectMonthlySpend(ws factory.OrgWorkstream, now time.Time) (float64, error) {
	st := h.config.Store
	spent, err := st.ProjectMonthSpend(ws.ID, now)
	if err != nil {
		return 0, err
	}
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	for _, id := range ws.Jobs {
		job, err := st.GetSaved(id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, err
		}
		usd, _ := factory.SpentIn(job, start, end)
		spent += usd
	}
	return spent, nil
}

func (h *Handler) checkProjectMonthlyCap(id string, pending float64) error {
	if h.config.Store == nil {
		return nil
	}
	ws, found, err := h.config.Store.Workstream(id)
	if err != nil || !found || ws.MonthlyLimitUSD == nil {
		return err
	}
	if pending >= *ws.MonthlyLimitUSD {
		return errProjectMonthlyCap
	}
	spent, err := h.projectMonthlySpend(ws, h.clock().UTC())
	if err != nil {
		return err
	}
	if spent+pending >= *ws.MonthlyLimitUSD {
		return errProjectMonthlyCap
	}
	return nil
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
	if errors.Is(err, errProjectMonthlyCap) {
		h.fail(w, http.StatusPaymentRequired, err.Error())
	} else {
		h.fail(w, http.StatusServiceUnavailable, "The project spending cap could not be checked.")
	}
	return true
}
