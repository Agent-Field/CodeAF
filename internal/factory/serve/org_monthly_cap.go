package serve

import (
	"errors"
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
	h.serveOrgScopeLimit(w, r, false)
}

func (h *Handler) orgScopeLimit(w http.ResponseWriter, r *http.Request) {
	h.serveOrgScopeLimit(w, r, true)
}

func (h *Handler) serveOrgScopeLimit(w http.ResponseWriter, r *http.Request, guarded bool) {
	if !h.requireVerb(w, h.spacesServed()) {
		return
	}
	// The cap is the operator's to save. Its read carries the month's spend
	// of the whole organization, which its administrators read (spend_readers.go).
	if r.Method == http.MethodPut && !h.requireOperator(w, r) || r.Method != http.MethodPut && !h.requireOrgSpendReader(w, r) {
		return
	}
	now := h.clock().UTC()
	var saved store.MySpaceSettings
	var err error
	if r.Method == http.MethodPut {
		change, rev, ok := h.readScopeLimitWrite(w, r, now, guarded)
		if !ok {
			return
		}
		if h.projectOnlyRefused(w, change) {
			return
		}
		saved, err = h.config.Store.ChangeMySpaceSettings(func(s *store.MySpaceSettings) error {
			if guarded && s.OrgLimitRev != rev {
				return errScopeLimitStale
			}
			s.OrgLimitUSD = change.LimitUSD
			if change.AlertThresholds != nil {
				s.OrgAlertThresholds = *change.AlertThresholds
			}
			s.OrgLimitRev++
			return nil
		})
		if errors.Is(err, errScopeLimitStale) {
			h.fail(w, http.StatusPreconditionFailed, err.Error())
			return
		}
		if h.failed(w, err) {
			return
		}
		h.recordOrg(r, record.SpendingChanged, "set organization monthly cap", orgObjectFactory, "")
	} else {
		if guarded && !h.scopeMonthOK(w, r, now) {
			return
		}
		saved, err = h.config.Store.MySpaceSettings()
		if h.failed(w, err) {
			return
		}
	}
	spent, err := h.orgMonthlySpend(now)
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, scopeLimitReceipt(now, saved.OrgLimitRev, saved.OrgLimitUSD, spent, saved.OrgAlertThresholds))
}

var errScopeLimitStale = errors.New("the spending limit changed; read it again before saving")

func validScopeLimit(limit *float64) bool {
	return limit == nil || *limit >= 0 && *limit <= api.OrgMonthlyCapMaxUSD
}

func roundedScopeLimit(limit *float64) *float64 {
	if limit == nil {
		return nil
	}
	usd := roundCents(*limit)
	return &usd
}

func scopeLimitReceipt(now time.Time, rev int, limit *float64, spent float64, thresholds []int) api.ScopeLimit {
	active := []int{}
	if limit != nil && *limit > 0 {
		for _, level := range thresholds {
			if spent >= *limit*(float64(level)/100) {
				active = append(active, level)
			}
		}
	}
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return api.ScopeLimit{
		OrgMonthlyCap: api.OrgMonthlyCap{
			Month: start.Format("2006-01"), LimitUSD: limit, SpentUSD: roundCents(spent),
			AtLimit: limit != nil && spent >= *limit,
		},
		Rev: rev, Currency: "USD", ResetAt: start.AddDate(0, 1, 0).Format(time.RFC3339),
		AlertThresholds: append([]int{}, thresholds...), ActiveAlertThresholds: active, AtCapBehavior: "pause",
	}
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
