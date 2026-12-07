package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/catalog"
)

func TestBoundedChatPicturePricesAllTokensAndRefusesUnknownRoutes(t *testing.T) {
	rates := []catalog.ChatImageRates{
		{Provider: "google-vertex/global", Prompt: 0.00000025, Completion: 0.0000015, Image: 0.00003},
	}
	plan, usd := boundedChatPicture("google/gemini-3.1-flash-lite-image", "1K", "1:1", 1, 0, "A cat", rates)
	if plan.Provider != rates[0].Provider || plan.MaxTokens != 2048 || usd == nil || *usd < 0.03668 || *usd > 0.037 {
		t.Fatalf("plan = %+v, price = %v", plan, usd)
	}
	for _, tc := range []struct {
		model, size string
		count, refs int
	}{
		{"other/image", "1K", 1, 0},
		{"google/gemini-3.1-flash-lite-image", "2K", 1, 0},
		{"google/gemini-3.1-flash-lite-image", "1K", 2, 0},
		{"google/gemini-3.1-flash-lite-image", "1K", 1, 1},
	} {
		if _, price := boundedChatPicture(tc.model, tc.size, "1:1", tc.count, tc.refs, "A cat", rates); price != nil {
			t.Errorf("quoted unsupported request: %+v", tc)
		}
	}
	rates[0].Image = 0.001
	if _, price := boundedChatPicture("google/gemini-3.1-flash-lite-image", "1K", "1:1", 1, 0, "A cat", rates); price != nil {
		t.Fatal("quoted a request over the $0.25 ceiling")
	}
}
