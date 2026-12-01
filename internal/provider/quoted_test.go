package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

func TestQuotedCompletionSendsOneRequestWithFixedLimits(t *testing.T) {
	const model = "vendor/quoted"
	attempts := 0
	client, err := NewClient(Config{
		APIKey: "fixture", BaseURL: "https://openrouter.ai/api/v1", Model: model,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			attempts++
			var body struct {
				Model     string `json:"model"`
				MaxTokens int    `json:"max_tokens"`
				Provider  struct {
					RequireParameters bool               `json:"require_parameters"`
					MaxPrice          map[string]float64 `json:"max_price"`
				} `json:"provider"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			prices := body.Provider.MaxPrice
			requestPrice, sent := prices["request"]
			if body.Model != model || body.MaxTokens != 768 || !body.Provider.RequireParameters ||
				prices["prompt"] != 0.12 || prices["completion"] != 0.24 || !sent || requestPrice != 0 {
				t.Fatalf("quoted request = %+v", body)
			}
			return &http.Response{StatusCode: 503, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"upstream unavailable"}}`))}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	messages := []ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "fixture"}}}}
	if _, err := client.CompleteQuoted(t.Context(), messages, 768, 0.12, 0.24); err == nil || attempts != 1 {
		t.Fatalf("attempts=%d, err=%v", attempts, err)
	}
}
