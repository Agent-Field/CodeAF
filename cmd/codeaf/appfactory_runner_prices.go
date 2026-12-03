package main

// ── codeaf app: A RUNNER MACHINE'S PRICE PER HOUR ──────────────────────────
//
// The engine's half of appwire.FactoryRunnerPricer: the factory's
// `runner_prices` in GET /v1/settings, changed by PATCH (an operator's
// write). A factory older than the setting answers settings without it and
// refuses a change of it.

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

var _ appwire.FactoryRunnerPricer = (*appBackend)(nil)

func (b *appBackend) FactoryRunnerPrices(ctx context.Context, p appwire.FactoryRunnerPricesParams) (appwire.FactoryRunnerPrices, error) {
	hub := b.factoryHub()
	got := struct {
		Prices map[string]float64 `json:"runner_prices"`
	}{}
	if p.Prices == nil {
		if err := hub.read(ctx, p.Factory, "/v1/settings", appFactorySmall, &got); err != nil {
			return appwire.FactoryRunnerPrices{}, err
		}
		return appwire.FactoryRunnerPrices{Prices: got.Prices}, nil
	}
	data, err := hub.sendWrite(ctx, hub.client, http.MethodPatch, p.Factory, "/v1/settings", struct {
		Prices map[string]float64 `json:"runner_prices"`
	}{p.Prices})
	if err != nil {
		return appwire.FactoryRunnerPrices{}, err
	}
	if json.Unmarshal(data, &got) != nil {
		return appwire.FactoryRunnerPrices{}, factoryTooOld()
	}
	return appwire.FactoryRunnerPrices{Prices: got.Prices}, nil
}
