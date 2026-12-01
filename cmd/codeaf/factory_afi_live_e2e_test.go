//go:build e2e

package main

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestLiveAfiBriefUsesQuotedOpenRouterModel(t *testing.T) {
	if os.Getenv("CODEAF_LIVE_AFI") != "1" {
		t.Skip("set CODEAF_LIVE_AFI=1 to make one paid OpenRouter request")
	}
	const model = "deepseek/deepseek-v4.1-flash"
	profile := liveFactoryProfileDir()
	key := liveFactoryKey
	if key == "" {
		t.Fatal("configured OpenRouter key unavailable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	price, err := factoryAfiPrice(profile)(ctx, key, model)
	if err != nil {
		t.Fatal(err)
	}
	bound := (price.Prompt*13024 + price.Completion*768) / 1e6
	if bound > 0.05 {
		t.Fatalf("live check would exceed approved test cap: %g", bound)
	}
	text, usd, err := factoryAfiComplete(ctx, key, model, `{"id":"task-1","title":"Review the daily plan","state":"up_next"}`, price)
	if err != nil || text == "" || usd <= 0 || usd > bound {
		t.Fatalf("model=%s usd=%g cap=%g err=%v", model, usd, bound, err)
	}
	t.Logf("request model=%s response model=%s spend_usd=%.8f", model, model, usd)
}
