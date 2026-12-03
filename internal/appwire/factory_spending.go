package appwire

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── THE FACTORY'S OWN SPENDING DEFAULTS ────────────────────────────────────
//
// factory.spending reads, and factory.spending_set changes the spending policy a
// factory keeps for every repository it watches ([factory.Spending]):
//
//   - default_budget_usd: the budget a job gets when it has none and its
//     repository's file names no default_budget. A positive amount, or null
//     for not set (the built-in $5). A job always has a budget, so 0 is refused.
//   - auto_start_max_usd: the most a job may be budgeted and still start on
//     its own; above it the job asks first. Zero or more, or null for not set
//     (the built-in $5). A repository's own stricter cap still holds. Zero
//     makes every job that would start on its own ask first.
//   - default_model: the model a step runs on when neither the step nor its
//     job names one, a model models.list offers, or "" for not set (the
//     runner's own default). A runner on one model for every task keeps it.
//
//   - repo_daily_caps_usd: optional repository cap map for UTC days. A patch
//     replaces the map, and null clears it.
//   - weekly_limit_usd: optional Factory job spending cap for a UTC week,
//     starting Monday. A patch can clear it with null.
//
// These period caps require expect on a write and apply at job admission.
//
// factory.spending_set PARAMS ARE {factory} AND THE FIELDS TO CHANGE, at
// least one: an absent field keeps the factory's value, null clears a figure
// and "" clears the model. `expect` is the policy as last read; sent, a
// factory that keeps anything else changes nothing and the call is
// [CodeStale]. Values are checked here as the factory checks them, so a
// request it would refuse is refused before anything is sent.
//
// ONLY THE OPERATOR MAY CHANGE THEM, because a default binds every
// repository and every person's work. A WRITE IS SENT ONCE; an outcome the
// engine cannot confirm is [CodeUncertain], and factory.spending says what was
// actually kept.

// The hello words for the spending settings this engine carries.
const (
	FeatureFactoryPeriodSpendCaps = "factory.period_spend_caps"
	FeatureFactoryDefaultBudget   = "factory.default_budget"
	FeatureFactoryAutoStartCap    = "factory.auto_start_cap"
	FeatureFactoryDefaultModel    = "factory.default_model"
	// FeatureFactoryRepoDailyAlertSent: factory.spending carries
	// alerts_today, the crossings the factory recorded today.
	FeatureFactoryRepoDailyAlertSent = "factory.repo_daily_alert_sent"
	FeatureFactoryWeekSpent          = "factory.week_spent"
	// FeatureFactoryRepoModels says factory.spending carries repo_models: a
	// repository's own default model, used in place of default_model for its
	// jobs. A patch replaces the map, and null clears it.
	FeatureFactoryRepoModels = "factory.repo_models"
	// FeatureFactoryRepoDailyAlert says factory.spending carries
	// repo_daily_alert_pct (1-99 percent of a repository's daily cap),
	// repo_daily_spent_usd (today's spend for each capped repository) and
	// repo_daily_alerting (the capped repositories past their percent), and
	// factory.spending_set takes repo_daily_alert_pct.
	FeatureFactoryRepoDailyAlert = "factory.repo_daily_alert"
)

// FactorySpendingValues is the optimistic spending snapshot.
type FactorySpendingValues struct {
	RepoDailyCapsUSD map[string]float64 `json:"repo_daily_caps_usd,omitempty"`
	WeeklyLimitUSD   *float64           `json:"weekly_limit_usd,omitempty"`
	DefaultBudgetUSD *float64           `json:"default_budget_usd" nullable:"true"`
	AutoStartMaxUSD  *float64           `json:"auto_start_max_usd" nullable:"true"`
	DefaultModel     string             `json:"default_model"`
	// RepoDailyAlertPct is each capped repository's alert share, 1..99
	// (hello factory.repo_daily_alert).
	RepoDailyAlertPct map[string]int    `json:"repo_daily_alert_pct,omitempty"`
	RepoModels        map[string]string `json:"repo_models,omitempty"`
}

// FactorySpending is both methods' answer: the connection and the values the
// factory keeps.
type FactorySpending struct {
	RepoDailyCapsUSD map[string]float64 `json:"repo_daily_caps_usd,omitempty"`
	WeeklyLimitUSD   *float64           `json:"weekly_limit_usd,omitempty"`
	Factory          string             `json:"factory"`
	DefaultBudgetUSD *float64           `json:"default_budget_usd" nullable:"true"`
	AutoStartMaxUSD  *float64           `json:"auto_start_max_usd" nullable:"true"`
	DefaultModel     string             `json:"default_model"`
	// RepoDailyAlertPct is each capped repository's alert share, 1..99
	// (hello factory.repo_daily_alert).
	RepoDailyAlertPct map[string]int `json:"repo_daily_alert_pct,omitempty"`
	// AlertsToday are the repositories whose spend reached their alert
	// share today, UTC (hello factory.repo_daily_alert_sent).
	AlertsToday []factory.SpendAlert `json:"alerts_today,omitempty"`
	// WeekSpentUSD is job spending this UTC week as the weekly limit counts
	// it; the operator's read only. Hello factory.week_spent.
	WeekSpentUSD *float64          `json:"week_spent_usd,omitempty"`
	RepoModels   map[string]string `json:"repo_models,omitempty"`
	// RepoDailySpentUSD is today's (UTC) job spend for each capped
	// repository; RepoDailyAlerting the ones past their alert percent. Read
	// only, and only on factory.spending.
	RepoDailySpentUSD map[string]float64 `json:"repo_daily_spent_usd,omitempty"`
	RepoDailyAlerting []string           `json:"repo_daily_alerting,omitempty"`
}

// FactorySpendingSetParams is factory.spending_set's params as they travel.
// The figures are null to clear; each field is optional.
type FactorySpendingSetParams struct {
	RepoDailyCapsUSD map[string]float64     `json:"repo_daily_caps_usd,omitempty" nullable:"true"`
	WeeklyLimitUSD   *float64               `json:"weekly_limit_usd,omitempty" nullable:"true"`
	Factory          string                 `json:"factory"`
	DefaultBudgetUSD *float64               `json:"default_budget_usd,omitempty" nullable:"true"`
	AutoStartMaxUSD  *float64               `json:"auto_start_max_usd,omitempty" nullable:"true"`
	DefaultModel     *string                `json:"default_model,omitempty"`
	RepoModels       map[string]string      `json:"repo_models,omitempty" nullable:"true"`
	Expect           *FactorySpendingValues `json:"expect,omitempty"`
	// RepoDailyAlertPct replaces every alert share; null clears them.
	RepoDailyAlertPct map[string]int `json:"repo_daily_alert_pct,omitempty" nullable:"true"`
}

// FactorySpendingSet is factory.spending_set as the engine is handed it: the
// connection and the change, already checked.
type FactorySpendingSet struct {
	Factory string
	Patch   api.SpendingPatch
}

// FactorySpendingKeeper is the engine's half of factory.spending and
// factory.spending_set.
type FactorySpendingKeeper interface {
	FactorySpending(ctx context.Context, id string) (FactorySpending, error)
	FactorySpendingSet(ctx context.Context, p FactorySpendingSet) (FactorySpending, error)
}

// FactorySpendingOf is one factory's [factory.Spending] as the wire says it.
func FactorySpendingOf(id string, s factory.Spending) FactorySpending {
	return FactorySpending{Factory: id, RepoDailyCapsUSD: s.RepoDailyCapsUSD, WeeklyLimitUSD: s.WeeklyLimitUSD, DefaultBudgetUSD: s.DefaultBudgetUSD, AutoStartMaxUSD: s.AutoStartMaxUSD, DefaultModel: s.DefaultModel,
		RepoDailyAlertPct: s.RepoDailyAlertPct, AlertsToday: s.AlertsToday, RepoModels: s.RepoModels}
}

// FactorySpendingViewOf is factory.spending's answer: the kept settings with
// today's spend, the repositories past their alert percent and, for the
// operator, the week's spend.
func FactorySpendingViewOf(id string, v api.SpendingRead) FactorySpending {
	out := FactorySpendingOf(id, v.Spending)
	out.RepoDailySpentUSD = v.RepoDailySpentUSD
	if alerting := v.Alerting(v.RepoDailySpentUSD); len(alerting) > 0 {
		out.RepoDailyAlerting = alerting
	}
	if w := v.WeekSpentUSD; w != nil && *w >= 0 {
		out.WeekSpentUSD = w
	}
	return out
}

func withFactorySpendingFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactorySpendingKeeper); ok {
		for _, word := range []string{FeatureFactoryDefaultBudget, FeatureFactoryAutoStartCap, FeatureFactoryDefaultModel, FeatureFactoryPeriodSpendCaps, FeatureFactoryRepoDailyAlert, FeatureFactoryRepoDailyAlertSent, FeatureFactoryWeekSpent, FeatureFactoryRepoModels} {
			hello = withFeature(hello, word)
		}
	}
	return hello
}

// spendingSetRaw is factory.spending_set's params as read: the figures stay
// raw so an absent one and a null one differ.
type spendingSetRaw struct {
	RepoDailyCapsUSD json.RawMessage        `json:"repo_daily_caps_usd,omitempty"`
	WeeklyLimitUSD   json.RawMessage        `json:"weekly_limit_usd,omitempty"`
	Factory          string                 `json:"factory"`
	DefaultBudgetUSD json.RawMessage        `json:"default_budget_usd"`
	AutoStartMaxUSD  json.RawMessage        `json:"auto_start_max_usd"`
	DefaultModel     *string                `json:"default_model"`
	RepoModels       json.RawMessage        `json:"repo_models,omitempty"`
	Expect           *FactorySpendingValues `json:"expect"`
	// RepoDailyAlertPct stays raw, as the figures do.
	RepoDailyAlertPct json.RawMessage `json:"repo_daily_alert_pct,omitempty"`
}

// DecodeSpendingSet reads factory.spending_set's params STRICTLY and checks
// them without asking anyone: a connection, at least one field, and values the
// factory would keep.
func DecodeSpendingSet(raw json.RawMessage) (FactorySpendingSet, error) {
	var p spendingSetRaw
	if err := decodeStrict("factory.spending_set", raw, &p); err != nil {
		return FactorySpendingSet{}, err
	}
	id, err := factoryID(strings.TrimSpace(p.Factory))
	if err != nil {
		return FactorySpendingSet{}, err
	}
	patch := api.SpendingPatch{RepoDailyCapsUSD: p.RepoDailyCapsUSD, WeeklyLimitUSD: p.WeeklyLimitUSD, DefaultBudgetUSD: p.DefaultBudgetUSD, AutoStartMaxUSD: p.AutoStartMaxUSD, DefaultModel: p.DefaultModel,
		RepoDailyAlertPct: p.RepoDailyAlertPct, RepoModels: p.RepoModels}
	if patch.Empty() {
		return FactorySpendingSet{}, Errorf(CodeBadParams, "name a spending field to change")
	}
	if err := checkSpending(patch.Apply(factory.Spending{})); err != nil {
		return FactorySpendingSet{}, err
	}
	if patch.ChangesPeriodCaps() && p.Expect == nil {
		return FactorySpendingSet{}, Errorf(CodeBadParams, "changing a spending limit requires expect from the last spending read")
	}
	if e := p.Expect; e != nil {
		expect := factory.Spending{RepoDailyCapsUSD: e.RepoDailyCapsUSD, WeeklyLimitUSD: e.WeeklyLimitUSD, DefaultBudgetUSD: e.DefaultBudgetUSD, AutoStartMaxUSD: e.AutoStartMaxUSD, DefaultModel: strings.TrimSpace(e.DefaultModel),
			RepoDailyAlertPct: e.RepoDailyAlertPct, RepoModels: e.RepoModels}
		if err := expect.Check(); err != nil {
			return FactorySpendingSet{}, Errorf(CodeBadParams, "expect: %s", err.Error())
		}
		patch.Expect = &expect
	}
	return FactorySpendingSet{Factory: id, Patch: patch}, nil
}

// checkSpending is bad_params for a patch that cannot be read or kept.
func checkSpending(next factory.Spending, err error) error {
	if err == nil {
		err = next.Check()
	}
	if err != nil {
		return Errorf(CodeBadParams, "%s", err.Error())
	}
	return nil
}

func spendingKeeper(e Engine, name string) (FactorySpendingKeeper, error) {
	k, ok := e.(FactorySpendingKeeper)
	if _, isFactory := e.(Factory); !ok || !isFactory {
		return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
	}
	return k, nil
}

func init() {
	methods["factory.spending"] = typed(func(e Engine, p FactoryRef) (*FactorySpending, error) {
		k, err := spendingKeeper(e, "factory.spending")
		if err != nil {
			return nil, err
		}
		id, err := factoryID(strings.TrimSpace(p.Factory))
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := k.FactorySpending(ctx, id)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
	methods["factory.spending_set"] = shaped[FactorySpendingSetParams, FactorySpending](func(e Engine, raw json.RawMessage) (*FactorySpending, error) {
		k, err := spendingKeeper(e, "factory.spending_set")
		if err != nil {
			return nil, err
		}
		p, err := DecodeSpendingSet(raw)
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := k.FactorySpendingSet(ctx, p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
