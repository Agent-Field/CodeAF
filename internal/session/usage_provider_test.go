package session

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/provider"
)

// A ledger row says which provider answered even when no billing kind was
// stated, and says nothing when nobody named one.
func TestAUsageRowNamesItsProvider(t *testing.T) {
	line := withUsageBilling(UsageLine{}, provider.BillingFact{Kind: provider.BillingUnknown, Provider: "openrouter.ai"})
	if line.Provider != "openrouter.ai" || line.Billing != "" {
		t.Fatalf("row = %+v", line)
	}
	if withUsageBilling(UsageLine{}, provider.BillingFact{}).Provider != "" {
		t.Fatal("a row named a provider nobody stated")
	}
}
