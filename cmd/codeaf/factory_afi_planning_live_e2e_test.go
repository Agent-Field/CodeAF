//go:build e2e

package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestLiveAfiPlanning(t *testing.T) {
	if os.Getenv(liveFactoryOptIn) != "1" || liveFactoryKey == "" {
		t.Skip("requires the live factory opt-in and a configured OpenRouter key")
	}
	const model = "deepseek/deepseek-v4.1-flash"
	const input = "Plan a review of a release checklist. Include a migration rehearsal and a rollback check."
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	profile := t.TempDir()
	t.Setenv("CODEAF_BASE_URL", "")
	cap, err := factoryAfiPlanningEstimate(profile)(ctx, liveFactoryKey, model, input)
	if err != nil || cap <= 0 || cap > .25 {
		t.Fatalf("planning quote unavailable (error: %t, quote: %g)", err != nil, cap)
	}
	prose, served, usd, err := factoryAfiPlanning(ctx, profile, serve.AgentTurn{
		Model: model, Text: input, Key: liveFactoryKey, Planning: &store.AfiPlanningQuote{USD: cap, Expires: time.Now().Add(time.Minute)},
	})
	t.Logf("requested %s, served %s, charged %.6f USD, quote %.6f USD", model, served, usd, cap)
	if err != nil || prose == "" || usd > cap || served != model && served != "deepseek/deepseek-v4.1-flash-1017" {
		t.Fatalf("quoted planning or model pin failed (error: %t)", err != nil)
	}
}
