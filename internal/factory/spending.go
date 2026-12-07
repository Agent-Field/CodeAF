package factory

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// ── THE FACTORY'S OWN SPENDING DEFAULTS ────────────────────────────────────
//
// Spending is what a factory says about money and models for EVERY repository
// it watches, said once instead of in each repository's `.codeaf/factory.yaml`.
// It is kept by the factory that serves the floor, beside its rules, so on a
// team it is the team's and lives on the shared server.
//
// EACH VALUE ONLY FILLS WHAT A REPOSITORY LEAVES UNSAID, with one tightening:
//
//   - DefaultBudgetUSD is the budget a job gets when it has none and its
//     repository's file names no `default_budget`; the built-in [DefaultJobBudget]
//     otherwise. A repository's own figure stands.
//   - AutoStartMaxUSD is the most a job may be budgeted and still start on its
//     own (`start.max_cost`); above it the job asks first. It replaces the
//     built-in figure where a repository says none, and where a repository says
//     one the stricter of the two holds. Zero makes every such job ask first.
//   - DefaultModel is the model a step runs on when neither the step nor its
//     job names one. It travels with the job ([Item.FactoryModel]). A runner on
//     one model for every task keeps that model.
//
// Nil figures and an empty model are not set: the built-in behaviour holds.
type Spending struct {
	// RepoDailyCapsUSD limits each named repository's job spending per UTC day.
	RepoDailyCapsUSD map[string]float64 `json:"repo_daily_caps_usd,omitempty"`
	// WeeklyLimitUSD limits job spending in the UTC week starting Monday.
	WeeklyLimitUSD   *float64 `json:"weekly_limit_usd,omitempty"`
	DefaultBudgetUSD *float64 `json:"default_budget_usd,omitempty"`
	AutoStartMaxUSD  *float64 `json:"auto_start_max_usd,omitempty"`
	DefaultModel     string   `json:"default_model,omitempty"`
	// RepoDailyAlertPct is, per repository with a daily cap, the share of
	// that cap (1 to 99 percent) at which the operator asked to be told. It
	// does nothing for a repository without a cap.
	RepoDailyAlertPct map[string]int `json:"repo_daily_alert_pct,omitempty"`
	// AlertsToday are the repositories whose spend reached their alert share
	// today (UTC), as the read finds them. It is never kept here and never
	// compared: the factory records crossings beside its jobs.
	AlertsToday []SpendAlert `json:"alerts_today,omitempty"`
	// RepoModels names a repository's own default model, used in place of
	// DefaultModel for that repository's jobs ([Spending.ModelFor]).
	RepoModels map[string]string `json:"repo_models,omitempty"`
}

// Alerting are the repositories whose spending today (spent, by lowercase
// owner/repo) has reached their alert percent of their daily cap, sorted.
func (s Spending) Alerting(spent map[string]float64) []string {
	out := []string{}
	for repo, pct := range s.RepoDailyAlertPct {
		if cap, ok := s.RepoDailyCapsUSD[repo]; ok && cap > 0 && spent[repo] >= cap*float64(pct)/100 {
			out = append(out, repo)
		}
	}
	slices.Sort(out)
	return out
}

// ModelFor is the default model a job on repo starts with: the repository's
// own when it names one, else the factory's.
func (s Spending) ModelFor(repo string) string {
	if model := s.RepoModels[strings.ToLower(strings.TrimSpace(repo))]; model != "" {
		return model
	}
	return s.DefaultModel
}

// BudgetMostUSD is the largest dollar figure a person may give a factory budget
// or start cap: a figure past it is a typo, not a budget.
const BudgetMostUSD = 10000.0

// Check refuses a value the factory would not keep: a default budget that is
// not above zero, a start cap below zero, either past [BudgetMostUSD], and a
// model that is not one model id ([ModelID]).
func (s Spending) Check() error {
	if v := s.DefaultBudgetUSD; v != nil && (!finite(*v) || *v <= 0 || *v > BudgetMostUSD) {
		return fmt.Errorf("the default budget is a number of dollars above zero and at most %g", BudgetMostUSD)
	}
	if v := s.AutoStartMaxUSD; v != nil && (!finite(*v) || *v < 0 || *v > BudgetMostUSD) {
		return fmt.Errorf("the most a job may cost to start on its own is a number of dollars, zero or more and at most %g", BudgetMostUSD)
	}
	if v := s.WeeklyLimitUSD; v != nil && !validPeriodCap(*v) {
		return fmt.Errorf("weekly_limit_usd must be between 0 and %g dollars", BudgetMostUSD)
	}
	if len(s.RepoDailyCapsUSD) > 100 {
		return fmt.Errorf("repo_daily_caps_usd allows up to 100 repositories")
	}
	for repo, cap := range s.RepoDailyCapsUSD {
		if len(repo) > 140 || repo != strings.ToLower(strings.TrimSpace(repo)) || !RepoName(repo) || !validPeriodCap(cap) {
			return fmt.Errorf("repo_daily_caps_usd needs lowercase owner/repo keys and caps between 0 and %g dollars", BudgetMostUSD)
		}
	}
	if len(s.RepoDailyAlertPct) > 100 {
		return fmt.Errorf("repo_daily_alert_pct allows up to 100 repositories")
	}
	for repo, pct := range s.RepoDailyAlertPct {
		if len(repo) > 140 || repo != strings.ToLower(strings.TrimSpace(repo)) || !RepoName(repo) || pct < 1 || pct > 99 {
			return fmt.Errorf("repo_daily_alert_pct needs lowercase owner/repo keys and 1 to 99 percent")
		}
	}
	if !ModelID(s.DefaultModel) {
		return ErrModelID
	}
	if len(s.RepoModels) > 100 {
		return fmt.Errorf("repo_models allows up to 100 repositories")
	}
	for repo, model := range s.RepoModels {
		if len(repo) > 140 || repo != strings.ToLower(strings.TrimSpace(repo)) || !RepoName(repo) {
			return fmt.Errorf("repo_models needs lowercase owner/repo keys")
		}
		if strings.TrimSpace(model) == "" || !ModelID(model) {
			return ErrModelID
		}
	}
	return nil
}

// AlertsCapped refuses an alert share on a repository with no daily cap: it
// is checked on the whole of what the factory would keep.
func (s Spending) AlertsCapped() error {
	for repo := range s.RepoDailyAlertPct {
		if _, capped := s.RepoDailyCapsUSD[repo]; !capped {
			return fmt.Errorf("repo_daily_alert_pct names %s, which has no daily cap", repo)
		}
	}
	return nil
}

func validPeriodCap(v float64) bool { return finite(v) && v >= 0 && v <= BudgetMostUSD }

// SamePeriodCaps compares the optional aggregate spending limits.
func (s Spending) SamePeriodCaps(o Spending) bool {
	return sameFigure(s.WeeklyLimitUSD, o.WeeklyLimitUSD) && maps.Equal(s.RepoDailyCapsUSD, o.RepoDailyCapsUSD) &&
		maps.Equal(s.RepoDailyAlertPct, o.RepoDailyAlertPct)
}

// Same says two readings keep the same values.
func (s Spending) Same(o Spending) bool {
	return s.SameDefaults(o) && s.SamePeriodCaps(o)
}

// SameDefaults compares the original Factory spending settings.
func (s Spending) SameDefaults(o Spending) bool {
	return sameFigure(s.DefaultBudgetUSD, o.DefaultBudgetUSD) && sameFigure(s.AutoStartMaxUSD, o.AutoStartMaxUSD) && s.DefaultModel == o.DefaultModel && maps.Equal(s.RepoModels, o.RepoModels)
}

func sameFigure(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
