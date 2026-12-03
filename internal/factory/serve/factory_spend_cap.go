package serve

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

var (
	errRepoDailyLimit     = errors.New("This repository has reached its daily spending cap.")
	errFactoryWeeklyLimit = errors.New("This Factory has reached its weekly spending limit.")
)

// factoryPeriodGate reads the existing job spending ledger once for one
// admission pass. The configured periods use UTC and the same job spend
// placement rule as the spending report.
func (h *Handler) factoryPeriodGate(policy factory.Spending) (func(string) error, error) {
	allow := func(string) error { return nil }
	if len(policy.RepoDailyCapsUSD) == 0 && policy.WeeklyLimitUSD == nil {
		return allow, nil
	}
	weekly, daily, err := h.periodSpent()
	if err != nil {
		return nil, err
	}
	return func(repo string) error {
		if policy.WeeklyLimitUSD != nil && weekly >= *policy.WeeklyLimitUSD {
			return errFactoryWeeklyLimit
		}
		repo = strings.ToLower(repo)
		if cap, limited := policy.RepoDailyCapsUSD[repo]; limited && daily[repo] >= cap {
			return errRepoDailyLimit
		}
		return nil
	}, nil
}

func (h *Handler) factoryPeriodRefused(w http.ResponseWriter, repo string) bool {
	if h.config.Store == nil {
		return false
	}
	policy, err := h.config.Store.Spending()
	if err == nil {
		var gate func(string) error
		gate, err = h.factoryPeriodGate(policy)
		if err == nil {
			if refused := gate(repo); refused != nil {
				h.fail(w, http.StatusPaymentRequired, refused.Error())
				return true
			}
			return false
		}
	}
	h.fail(w, http.StatusServiceUnavailable, "The Factory spending limits could not be checked.")
	return true
}

// periodSpent is job spending this UTC week (from Monday) and today by
// repository, the figures the period limits are held to.
func (h *Handler) periodSpent() (weekly float64, daily map[string]float64, err error) {
	items, err := h.config.Store.ListReadOnly()
	if err != nil {
		return 0, nil, err
	}
	now := h.clock().UTC()
	year, month, day := now.Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	tomorrow := today.AddDate(0, 0, 1)
	monday := today.AddDate(0, 0, -(int(now.Weekday())+6)%7)
	weekEnd := monday.AddDate(0, 0, 7)
	daily = make(map[string]float64)
	for _, item := range items {
		if usd, in := factory.SpentIn(item, monday, weekEnd); in {
			weekly += usd
		}
		if usd, in := factory.SpentIn(item, today, tomorrow); in {
			daily[strings.ToLower(factory.RepoOf(item))] += usd
		}
	}
	return weekly, daily, nil
}
