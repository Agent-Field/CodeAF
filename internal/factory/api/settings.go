package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// FactorySettings carries only runner policy, never host credentials.
type FactorySettings = store.RunnerSettings

type PatchFactorySettings struct {
	RunnerTimeoutSeconds    *int  `json:"runner_timeout_s,omitempty"`
	KeepOutputDays          *int  `json:"keep_output_days,omitempty"`
	KeepOutputMB            *int  `json:"keep_output_mb,omitempty"`
	ReadOnArrival           *bool `json:"read_on_arrival,omitempty"`
	ExternalLinkPreviews    *bool `json:"external_link_previews,omitempty"`
	ExternalLinkPreviewsRev *int  `json:"external_link_previews_rev,omitempty"`
	// AgentRunner is "driver" or "server" (factory.AgentRunner*), and only
	// one of the choices the server offers in [FactorySettingsView].
	AgentRunner *string `json:"agent_runner,omitempty"`
	// RunnerPrices sets the price per hour, in US dollars, of each machine
	// named; 0 takes a machine's price off. Machines not named keep theirs.
	RunnerPrices map[string]float64 `json:"runner_prices,omitempty"`
}

// FactorySettingsView is GET /v1/settings's answer and the answer to a PATCH
// of it: the settings everyone in the organization may read (only the
// operator may change them), and AgentRunners, the places this server can run
// an organization workstream's agent. A choice not listed is not offered.
type FactorySettingsView struct {
	FactorySettings
	AgentRunners []string `json:"agent_runners"`
}

// Spending is GET /v1/spending and the answer to a PATCH of it: the factory's
// default budget, its cap on what starts on its own, and its default model,
// each absent when not set (factory.Spending).
type Spending = factory.Spending

// SpendingRead is GET /v1/spending's answer: the policy, and for the operator
// WeekSpentUSD, job spending this UTC week (from Monday) as the weekly limit
// counts it.
type SpendingRead struct {
	factory.Spending
	WeekSpentUSD *float64 `json:"week_spent_usd,omitempty"`
	// RepoDailySpentUSD is, for each capped repository the reader may see,
	// what its jobs have spent today (UTC).
	RepoDailySpentUSD map[string]float64 `json:"repo_daily_spent_usd,omitempty"`
}

// SpendingView is the same GET /v1/spending answer under its other name.
type SpendingView = SpendingRead

// SpendingPatch is the whole PATCH /v1/spending body. A field that is absent
// keeps the factory's value; a figure sent as null, and a model sent as "",
// clear it. Expect is the values as the writer last read them: sent, a factory
// that keeps anything else writes nothing and answers 409.
type SpendingPatch struct {
	RepoDailyCapsUSD json.RawMessage `json:"repo_daily_caps_usd,omitempty"`
	WeeklyLimitUSD   json.RawMessage `json:"weekly_limit_usd,omitempty"`
	DefaultBudgetUSD json.RawMessage `json:"default_budget_usd,omitempty"`
	AutoStartMaxUSD  json.RawMessage `json:"auto_start_max_usd,omitempty"`
	DefaultModel     *string         `json:"default_model,omitempty"`
	// RepoModels replaces the per-repository models; null clears them.
	RepoModels json.RawMessage `json:"repo_models,omitempty"`
	Expect     *Spending       `json:"expect,omitempty"`
	// RepoDailyAlertPct replaces every repository's alert share, an object
	// of owner/name to 1..99; null clears them all.
	RepoDailyAlertPct json.RawMessage `json:"repo_daily_alert_pct,omitempty"`
}

// Empty says the patch changes nothing.
func (p SpendingPatch) Empty() bool {
	return len(p.DefaultBudgetUSD) == 0 && len(p.AutoStartMaxUSD) == 0 && p.DefaultModel == nil && len(p.RepoModels) == 0 && len(p.RepoDailyAlertPct) == 0 && !p.ChangesPeriodCaps()
}

// ChangesPeriodCaps reports whether a patch replaces either period limit.
func (p SpendingPatch) ChangesPeriodCaps() bool {
	return len(p.RepoDailyCapsUSD) > 0 || len(p.WeeklyLimitUSD) > 0 || len(p.RepoDailyAlertPct) > 0
}

// Apply is cur with the patch's fields in place, or why a figure cannot be read.
func (p SpendingPatch) Apply(cur factory.Spending) (factory.Spending, error) {
	var err error
	if cur.WeeklyLimitUSD, err = patchFigure(p.WeeklyLimitUSD, cur.WeeklyLimitUSD); err != nil {
		return cur, fmt.Errorf("weekly_limit_usd: %w", err)
	}
	if len(p.RepoDailyCapsUSD) > 0 {
		var entries map[string]*float64
		if err := json.Unmarshal(p.RepoDailyCapsUSD, &entries); err != nil {
			return cur, errors.New("repo_daily_caps_usd must be an object or null")
		}
		cur.RepoDailyCapsUSD = make(map[string]float64, len(entries))
		for repo, cap := range entries {
			if cap == nil {
				return cur, errors.New("each repo_daily_caps_usd value must be a number")
			}
			cur.RepoDailyCapsUSD[repo] = *cap
		}
	}
	if len(p.RepoDailyAlertPct) > 0 {
		if cur.RepoDailyAlertPct, err = patchAlerts(p.RepoDailyAlertPct); err != nil {
			return cur, err
		}
	} else {
		// A cap taken away takes its alert with it.
		maps.DeleteFunc(cur.RepoDailyAlertPct, func(repo string, _ int) bool {
			_, capped := cur.RepoDailyCapsUSD[repo]
			return !capped
		})
	}
	if cur.DefaultBudgetUSD, err = patchFigure(p.DefaultBudgetUSD, cur.DefaultBudgetUSD); err != nil {
		return cur, fmt.Errorf("default_budget_usd: %w", err)
	}
	if cur.AutoStartMaxUSD, err = patchFigure(p.AutoStartMaxUSD, cur.AutoStartMaxUSD); err != nil {
		return cur, fmt.Errorf("auto_start_max_usd: %w", err)
	}
	if p.DefaultModel != nil {
		cur.DefaultModel = strings.TrimSpace(*p.DefaultModel)
	}
	if len(p.RepoModels) > 0 {
		var models map[string]string
		if err := json.Unmarshal(p.RepoModels, &models); err != nil {
			return cur, errors.New("repo_models must be an object of model ids, or null")
		}
		cur.RepoModels = models
		for repo, model := range models {
			cur.RepoModels[repo] = strings.TrimSpace(model)
		}
	}
	return cur, nil
}

// patchFigure is one money field of a patch: absent keeps was, null clears it.
func patchFigure(raw json.RawMessage, was *float64) (*float64, error) {
	switch strings.TrimSpace(string(raw)) {
	case "":
		return was, nil
	case "null":
		return nil, nil
	}
	var usd float64
	if err := json.Unmarshal(raw, &usd); err != nil {
		return was, errors.New("a figure is a number of dollars, or null for none")
	}
	return &usd, nil
}
