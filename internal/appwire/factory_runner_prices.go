package appwire

import (
	"context"
	"encoding/json"
	"strings"
)

// ── factory.runner_prices: WHAT AN HOUR OF A RUNNER MACHINE COSTS ──────────
//
// The operator prices each runner machine by the hour, in US dollars, in the
// factory's settings. A job's runner_time rows carry usd and priced_seconds
// only for time a priced machine ran, at the price in force when each hold
// ended; an unpriced machine's time carries no amount and a later price
// rewrites nothing. Without `prices` the method answers the prices; with them
// the factory sets each machine named (0 takes its price off, machines not
// named keep theirs), an operator's write, and answers the new prices.

// FeatureFactoryRunnerPrices is announced in hello when the engine serves
// factory.runner_prices.
const FeatureFactoryRunnerPrices = "factory.runner_prices"

// FactoryRunnerPricesParams reads the prices, or sets those named in Prices.
type FactoryRunnerPricesParams struct {
	Factory string             `json:"factory"`
	Prices  map[string]float64 `json:"prices,omitempty"`
}

// FactoryRunnerPrices is each priced machine's US dollars per hour.
type FactoryRunnerPrices struct {
	Prices map[string]float64 `json:"prices"`
}

// FactoryRunnerPricer is the engine's half of factory.runner_prices.
type FactoryRunnerPricer interface {
	FactoryRunnerPrices(ctx context.Context, p FactoryRunnerPricesParams) (FactoryRunnerPrices, error)
}

func withFactoryRunnerPricesFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryRunnerPricer); ok {
		hello = withFeature(hello, FeatureFactoryRunnerPrices)
	}
	return hello
}

func init() {
	methods["factory.runner_prices"] = shaped[FactoryRunnerPricesParams, FactoryRunnerPrices](runnerPrices)
}

func runnerPrices(e Engine, raw json.RawMessage) (*FactoryRunnerPrices, error) {
	a, ok := e.(FactoryRunnerPricer)
	if _, isFactory := e.(Factory); !ok || !isFactory {
		return nil, Errorf(CodeUnknownMethod, "this engine does not serve factory.runner_prices")
	}
	var p FactoryRunnerPricesParams
	if err := decodeStrict("factory.runner_prices", raw, &p); err != nil {
		return nil, err
	}
	var err error
	if p.Factory, err = factoryID(strings.TrimSpace(p.Factory)); err != nil {
		return nil, err
	}
	for machine, usd := range p.Prices {
		if strings.TrimSpace(machine) == "" || usd < 0 {
			return nil, Errorf(CodeBadParams, "each price names a machine and is $0 or more an hour")
		}
	}
	out, err := a.FactoryRunnerPrices(context.Background(), p)
	if err != nil {
		return nil, err
	}
	if out.Prices == nil {
		out.Prices = map[string]float64{}
	}
	return &out, nil
}
