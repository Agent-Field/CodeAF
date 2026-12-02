package appwire

import (
	"strings"
)

// A STANDING ORDER'S PRICE, QUOTED BEFORE IT IS SWITCHED ON (FL6b).
//
// orders.estimate prices one run of a workstream's order from the brief and the
// model the order would run on, and says how many runs a week its when makes.
// It spends nothing and keeps nothing. It is always an estimate: a run's real
// spend is bounded by its own budget per run, which this never changes.

// FeatureOrderEstimate is the hello word that says this engine serves
// orders.estimate.
const FeatureOrderEstimate = "order_estimate"

// OrderRunExchanges is how many model exchanges the catalog estimate assumes
// one run of a standing order makes: a run is a short piece of agent work, not
// one reply.
const OrderRunExchanges = 6

// OrderEstimatePastMin is how many finished, priced runs of the workstream's
// orders make their average the quote instead of the catalog's.
const OrderEstimatePastMin = 3

// The basis an order's quote was made from.
const (
	OrderEstimateCatalog  = "catalog"
	OrderEstimatePastRuns = "past_runs"
)

// OrderEstimateParams is what orders.estimate takes.
type OrderEstimateParams struct {
	Does       string `json:"does"`
	Workstream string `json:"workstream"`
	// When is optional; given, the quote says runs and spend per week.
	When            string   `json:"when,omitempty"`
	BudgetPerRunUSD *float64 `json:"budget_per_run_usd,omitempty"`
}

// OrderEstimate is what orders.estimate answers.
type OrderEstimate struct {
	// Model is the model a run would use: the workstream's.
	Model string `json:"model"`
	// Estimate is always true: this is a forecast, not a price.
	Estimate  bool    `json:"estimate"`
	Basis     string  `json:"basis" enum:"catalog,past_runs"`
	USDPerRun float64 `json:"usd_per_run"`
	Exchanges int     `json:"exchanges"`
	// CapUSD is the budget per run that bounds what one run may spend.
	CapUSD      *float64 `json:"cap_usd,omitempty"`
	RunsPerWeek int      `json:"runs_per_week"`
	USDPerWeek  *float64 `json:"usd_per_week,omitempty"`
	PastRuns    int      `json:"past_runs"`
	PastAvgUSD  *float64 `json:"past_avg_usd,omitempty"`
}

// OrderEstimator is an engine that quotes a standing order.
type OrderEstimator interface {
	EstimateOrder(OrderEstimateParams) (OrderEstimate, error)
}

// OrderEstimateFrom folds a quote: the catalog price of OrderRunExchanges
// exchanges, or the average of past runs once there are enough of them; the
// weekly figure takes no run above its cap.
func OrderEstimateFrom(model Model, does string, past []float64, runsPerWeek int, capUSD *float64) (OrderEstimate, error) {
	e := OrderEstimate{Model: model.ID, Estimate: true, Basis: OrderEstimateCatalog, Exchanges: OrderRunExchanges, CapUSD: capUSD, RunsPerWeek: runsPerWeek, PastRuns: len(past)}
	if len(past) > 0 {
		sum := 0.0
		for _, usd := range past {
			sum += usd
		}
		avg := sum / float64(len(past))
		e.PastAvgUSD = &avg
	}
	if e.PastAvgUSD != nil && len(past) >= OrderEstimatePastMin {
		e.Basis, e.USDPerRun = OrderEstimatePastRuns, *e.PastAvgUSD
	} else {
		one, err := EstimateChatStartUSD(model, does, 0)
		if err != nil {
			return OrderEstimate{}, Errorf(CodeConflict, "this order's model has no price to estimate from")
		}
		e.USDPerRun = one * OrderRunExchanges
	}
	if runsPerWeek > 0 {
		run := e.USDPerRun
		if capUSD != nil && *capUSD < run {
			run = *capUSD
		}
		week := run * float64(runsPerWeek)
		e.USDPerWeek = &week
	}
	return e, nil
}

func withOrderEstimateFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(OrderEstimator); !ok {
		return hello
	}
	return withFeature(hello, FeatureOrderEstimate)
}

func init() {
	methods["orders.estimate"] = typed(func(e Engine, p OrderEstimateParams) (*OrderEstimate, error) {
		o, ok := e.(OrderEstimator)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve orders.estimate")
		}
		p.Does, p.Workstream, p.When = strings.TrimSpace(p.Does), strings.TrimSpace(p.Workstream), strings.TrimSpace(p.When)
		switch {
		case p.Does == "":
			return nil, Errorf(CodeBadParams, "a standing order needs something to do")
		case len(p.Does) > orderTextMost:
			return nil, Errorf(CodeBadParams, "what a standing order does is at most %d characters", orderTextMost)
		case p.Workstream == "" || len(p.Workstream) > 200 || strings.ContainsAny(p.Workstream, "\r\n\t"):
			return nil, Errorf(CodeBadParams, "workstream is a workstream's id")
		case p.BudgetPerRunUSD != nil && *p.BudgetPerRunUSD <= 0:
			return nil, Errorf(CodeBadParams, "a budget per run is above zero")
		}
		out, err := o.EstimateOrder(p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
