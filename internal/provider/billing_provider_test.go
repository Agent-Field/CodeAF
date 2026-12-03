package provider

import "testing"

// Every attempt names the provider road that answered, whether or not a
// billing kind was stated; two answers from different roads name none.
func TestAnAttemptNamesItsProvider(t *testing.T) {
	c := &Client{config: Config{BaseURL: "https://OpenRouter.ai/api/v1"}}
	if got := c.attemptBilling(false); got.Provider != "openrouter.ai" || got.Known() {
		t.Fatalf("unstated road = %+v", got)
	}
	c.config.SourceID = "ollama-studio"
	c.config.Billing = MeteredDoorFact("anthropic", "key")
	if got := c.attemptBilling(false); got.Provider != "ollama-studio" || !got.Known() {
		t.Fatalf("stated road = %+v", got)
	}
	a, b := BillingFact{Kind: BillingUnknown, Provider: "x"}, BillingFact{Kind: BillingUnknown, Provider: "y"}
	if got := foldBilling(a, b); got.Provider != "" {
		t.Fatalf("two roads folded to %q", got.Provider)
	}
}
