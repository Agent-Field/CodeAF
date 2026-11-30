package serve

import (
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

const orgMonthlyCapWords = "The organization's monthly spending cap has been reached. Ask the operator to review it in Settings."

var errOrgMonthlyCap = errors.New(orgMonthlyCapWords)

func (h *Handler) orgMonthlyCap(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.spacesServed()) || !h.requireOperator(w, r) {
		return
	}
	var saved store.MySpaceSettings
	var err error
	if r.Method == http.MethodPut {
		var body api.OrgMonthlyCapPut
		if !h.decode(w, r, &body, false) {
			return
		}
		if body.LimitUSD == nil || math.IsNaN(*body.LimitUSD) || *body.LimitUSD < 0 || *body.LimitUSD > api.OrgMonthlyCapMaxUSD {
			h.fail(w, http.StatusUnprocessableEntity, "limit_usd must be between 0 and 1000000")
			return
		}
		limit := roundCents(*body.LimitUSD)
		saved, err = h.config.Store.ChangeMySpaceSettings(func(s *store.MySpaceSettings) error {
			s.OrgLimitUSD = &limit
			return nil
		})
		if h.failed(w, err) {
			return
		}
		h.recordOrg(r, record.SpendingChanged, "set organization monthly cap", orgObjectFactory, "")
	} else {
		saved, err = h.config.Store.MySpaceSettings()
		if h.failed(w, err) {
			return
		}
	}
	now := h.clock().UTC()
	spent, err := h.orgMonthlySpend(now)
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, api.OrgMonthlyCap{
		Month: now.Format("2006-01"), LimitUSD: saved.OrgLimitUSD, SpentUSD: roundCents(spent),
		AtLimit: saved.OrgLimitUSD != nil && spent >= *saved.OrgLimitUSD,
	})
}

// orgMonthlySpend uses the same stored receipts as the space and Factory
// spending views. Job spend uses the Factory ledger's placement convention.
func (h *Handler) orgMonthlySpend(now time.Time) (float64, error) {
	spent, err := h.config.Store.WorkstreamMonthSpend(now)
	if err != nil {
		return 0, err
	}
	jobs, err := h.config.Store.ListSaved()
	if err != nil {
		return 0, err
	}
	scouts, err := h.config.Store.Scouts(now)
	if err != nil {
		return 0, err
	}
	spent += scouts.Month
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	for _, job := range jobs {
		usd, _ := factory.SpentIn(job, start, end)
		spent += usd
	}
	return spent, nil
}

// checkOrgMonthlyCap also accounts for the caller's still-unposted turn.
func (h *Handler) checkOrgMonthlyCap(pending float64) error {
	if !h.spacesServed() {
		return nil
	}
	s, err := h.config.Store.MySpaceSettings()
	if err != nil || s.OrgLimitUSD == nil {
		return err
	}
	if *s.OrgLimitUSD == 0 {
		return errOrgMonthlyCap
	}
	spent, err := h.orgMonthlySpend(h.clock().UTC())
	if err != nil {
		return err
	}
	if spent+pending >= *s.OrgLimitUSD {
		return errOrgMonthlyCap
	}
	return nil
}

// orgMonthlyCapRefused keeps the limit amount and the organization's spend
// private while explaining why a new run cannot start.
func orgMonthlyCapRefused(err error) (int, string) {
	if errors.Is(err, errOrgMonthlyCap) {
		return http.StatusPaymentRequired, orgMonthlyCapWords
	}
	return http.StatusServiceUnavailable, "The organization's spending cap could not be checked."
}

func (h *Handler) orgSpendRefused(w http.ResponseWriter) bool {
	err := h.checkOrgMonthlyCap(0)
	if err == nil {
		return false
	}
	status, words := orgMonthlyCapRefused(err)
	h.fail(w, status, words)
	return true
}
