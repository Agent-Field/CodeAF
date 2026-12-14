package main

import (
	"context"
	"errors"
	"github.com/Agent-Field/codeaf/internal/guard"
	"strings"
	"sync"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

// factoryMeterServices names each Factory service's access setting. The
// operator's ./setup.sh makes all three; the services hold these and no
// provider key (deploy/org/README.md, "Factory spend").
var factoryMeterServices = []struct{ name, setting string }{
	{serve.FactoryRunner, "CODEAF_FACTORY_RUNNER_MODEL_TOKEN"},
	{"swe-af", "CODEAF_FACTORY_SWEAF_MODEL_TOKEN"},
	{"pr-af", "CODEAF_FACTORY_PRAF_MODEL_TOKEN"},
}

// factoryMeterSettings reads the Factory's model door from the server's
// environment: get reads the server's own CODEAF_ settings (env.Get), and
// providerKey is the server's OPENROUTER_API_KEY, which is not one of them. It
// is off (nil) until the operator gives the Factory services their accesses.
// The key it calls the provider with is the server's own:
// CODEAF_FACTORY_MODEL_KEY, else providerKey, else the organization's key saved
// in Settings (resolved per call by the door). No error repeats a value.
func factoryMeterSettings(get func(string) string, providerKey, profileDir string) (*serve.FactoryMeterConfig, error) {
	services := map[string]string{}
	for _, s := range factoryMeterServices {
		token := strings.TrimSpace(get(s.setting))
		if token == "" {
			continue
		}
		if !serve.FactoryServiceAccessShape(token) {
			return nil, errors.New(s.setting + " must be a Factory service access (at least 32 characters with no space, made by ./setup.sh), never a provider key")
		}
		services[s.name] = token
	}
	if len(services) == 0 {
		return nil, nil
	}
	cfg := &serve.FactoryMeterConfig{
		Upstream:    strings.TrimRight(strings.TrimSpace(get("CODEAF_FACTORY_MODEL_UPSTREAM")), "/"),
		UpstreamKey: strings.TrimSpace(get("CODEAF_FACTORY_MODEL_KEY")),
		ModelURL:    strings.TrimSpace(get("CODEAF_FACTORY_MODEL_URL")),
		Services:    services,
	}
	// The model listing and the completer must use the same resolved base.
	if cfg.Upstream == "" {
		cfg.Upstream = factoryWorkstreamAgentBaseURL()
	}
	if cfg.UpstreamKey == "" {
		cfg.UpstreamKey = strings.TrimSpace(providerKey)
	}
	if profileDir != "" {
		models := factoryMeterCatalog(cfg.Upstream, cfg.UpstreamKey, profileDir)
		cfg.CompleterFor = hostedCompleterFor(profileDir, func(id string) string { return models().PricedID(id) })
		cfg.ModelPrice = func(model string) (float64, float64, bool) {
			model = strings.TrimPrefix(strings.TrimSpace(model), "openrouter/")
			return models().PriceNow(model)
		}
	}
	return cfg, nil
}

// Estimation and endpoint lookups share the same catalog snapshot.
func factoryMeterCatalog(base, key, profileDir string) func() *catalog.Catalog {
	models := sync.OnceValue(func() *catalog.Catalog {
		return catalog.Load(context.Background(), catalog.Options{BaseURL: base, APIKey: key, Dir: profileDir, NoDedicatedMedia: true})
	})
	// Warm it now, so the first Factory call does not wait on the fetch.
	guard.Go("app/factory-meter-prices", func() { models() })
	return models
}
