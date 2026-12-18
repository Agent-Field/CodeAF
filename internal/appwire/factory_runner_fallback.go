package appwire

import (
	"context"
	"strings"
)

const FeatureFactoryRunnerFallback = "factory.runner_fallback"

// An omitted enabled reads the preference, false revokes it.
type FactoryRunnerFallbackParams struct {
	Factory string `json:"factory"`
	Enabled *bool  `json:"enabled,omitempty"`
}

type FactoryRunnerFallback struct {
	Enabled bool `json:"enabled"`
	Allowed bool `json:"allowed"`
}

type FactoryRunnerFallbackKeeper interface {
	FactoryRunnerFallback(context.Context, string, *bool) (FactoryRunnerFallback, error)
}

func init() {
	methods[FeatureFactoryRunnerFallback] = typed(func(e Engine, p FactoryRunnerFallbackParams) (*FactoryRunnerFallback, error) {
		f, ok := e.(FactoryRunnerFallbackKeeper)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not manage a personal runner")
		}
		id, err := factoryID(strings.TrimSpace(p.Factory))
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := f.FactoryRunnerFallback(ctx, id, p.Enabled)
		return &out, err
	})
}
