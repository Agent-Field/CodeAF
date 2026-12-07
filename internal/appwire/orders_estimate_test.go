package appwire

import (
	"encoding/json"
	"math"
	"testing"
)

type fakeOrderEstimator struct {
	Engine
	asked []OrderEstimateParams
}

func (f *fakeOrderEstimator) EstimateOrder(p OrderEstimateParams) (OrderEstimate, error) {
	f.asked = append(f.asked, p)
	return OrderEstimate{Model: "m", Estimate: true, USDPerRun: 0.5}, nil
}

func orderEstimateNear(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// A STANDING ORDER'S PRICE IS QUOTED FROM THE MODEL CATALOG until the
// workstream's past runs say better, and it is always labelled an estimate.
func TestAnOrderEstimateComesFromTheCatalogThenFromPastRuns(t *testing.T) {
	in, out := 1.0, 2.0
	model := Model{ID: "m", PriceInPerM: &in, PriceOutPerM: &out}
	one, err := EstimateChatStartUSD(model, "draft it", 0)
	if err != nil {
		t.Fatal(err)
	}
	e, err := OrderEstimateFrom(model, "draft it", nil, 4, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !e.Estimate || e.Model != "m" || e.Basis != OrderEstimateCatalog || e.Exchanges != OrderRunExchanges || !orderEstimateNear(e.USDPerRun, one*OrderRunExchanges) {
		t.Fatalf("catalog estimate = %+v", e)
	}
	if e.RunsPerWeek != 4 || e.USDPerWeek == nil || !orderEstimateNear(*e.USDPerWeek, 4*e.USDPerRun) || e.PastRuns != 0 || e.PastAvgUSD != nil {
		t.Fatalf("weekly = %+v", e)
	}
	// Three past runs or more: their average is the quote.
	past, err := OrderEstimateFrom(model, "draft it", []float64{0.1, 0.2, 0.3}, 1, nil)
	if err != nil || past.Basis != OrderEstimatePastRuns || past.PastRuns != 3 || past.PastAvgUSD == nil || !orderEstimateNear(*past.PastAvgUSD, 0.2) || !orderEstimateNear(past.USDPerRun, 0.2) {
		t.Fatalf("past estimate = %+v, %v", past, err)
	}
	// The per-run cap bounds the weekly figure: a run stops at its budget.
	cap := 0.05
	capped, _ := OrderEstimateFrom(model, "draft it", []float64{0.1, 0.2, 0.3}, 2, &cap)
	if capped.CapUSD == nil || !orderEstimateNear(*capped.USDPerWeek, 0.1) {
		t.Fatalf("capped = %+v", capped)
	}
	// No price in the catalog and no past runs: nothing to quote from.
	if _, err := OrderEstimateFrom(Model{ID: "x"}, "draft it", nil, 1, nil); err == nil {
		t.Fatal("an order was priced from nothing")
	}
}

func TestOrdersEstimateChecksItsWords(t *testing.T) {
	f := &fakeOrderEstimator{}
	for _, params := range []string{
		`{"does":"","workstream":"w"}`,
		`{"does":"draft it","workstream":""}`,
		`{"does":"draft it","workstream":"w","budget_per_run_usd":0}`,
	} {
		if _, err := methods["orders.estimate"].call(f, json.RawMessage(params)); wireCode(t, err) != CodeBadParams {
			t.Fatalf("%s: %v", params, err)
		}
	}
	if _, err := methods["orders.estimate"].call(f, json.RawMessage(`{"does":" draft it ","workstream":" w ","when":" every 1d "}`)); err != nil {
		t.Fatal(err)
	}
	if len(f.asked) != 1 || f.asked[0].Does != "draft it" || f.asked[0].Workstream != "w" || f.asked[0].When != "every 1d" {
		t.Fatalf("asked %+v", f.asked)
	}
	if h := withOrderEstimateFeature(Hello{}, f); len(h.Features) != 1 || h.Features[0] != FeatureOrderEstimate {
		t.Fatalf("hello = %+v", h)
	}
	type plain struct{ Engine }
	if h := withOrderEstimateFeature(Hello{}, plain{}); len(h.Features) != 0 {
		t.Fatalf("an engine that quotes no orders said %v", h.Features)
	}
}
