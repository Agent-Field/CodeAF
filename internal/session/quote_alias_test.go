package session

import "testing"

// A SESSION'S MODEL CLIENTS PRICE A FLOATING ALIAS AT ITS TARGET. The router
// lists no endpoints under an alias, so a quoted call reads its ceiling from
// the target's listing through the session's PricedID seam (the provider's
// quote applies it); the request itself still names the alias. A session
// wired with no seam prices the alias as written, whose empty listing refuses.
func TestTheSessionClientCarriesThePricedIDSeam(t *testing.T) {
	const alias, target = "~vendor/alias-latest", "vendor/alias-0731"
	cfg := Config{Model: alias, APIKey: "fixture", BaseURL: "https://openrouter.ai/api/v1",
		PricedID: func(model string) string {
			if model == alias {
				return target
			}
			return model
		}}
	settings := cfg.clientConfig(alias, 0)
	if settings.Model != alias || settings.PricedModel(alias) != target {
		t.Fatalf("client sends %q and prices %q; want it sent as %q and priced as %q", settings.Model, settings.PricedModel(alias), alias, target)
	}
	cfg.PricedID = nil
	if got := cfg.clientConfig(alias, 0).PricedModel(alias); got != alias {
		t.Fatalf("an unwired session prices the alias as %q, want it as written", got)
	}
}
