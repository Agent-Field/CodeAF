package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

func TestQuoteBudgetRefusesPromptBeforeDispatch(t *testing.T) {
	client, attempts, _ := quoteBudgetFixture(t, 0.01)
	quote := &QuoteBudget{ID: "prompt", Model: "vendor/quoted", USD: 0.001, PromptPerMillion: 100, CompletionPerMillion: 10}
	_, err := client.CompleteWithinQuote(t.Context(), quote, quoteMessages(strings.Repeat("a", 1000)), 512)
	if !errors.Is(err, ErrQuotePrompt) || *attempts != 0 {
		t.Fatalf("attempts=%d err=%v", *attempts, err)
	}
}

func TestQuoteBudgetCapsOutputAndKeepsNormalCharge(t *testing.T) {
	client, attempts, tokens := quoteBudgetFixture(t, 0.001)
	quote := &QuoteBudget{ID: "normal", Model: "vendor/quoted", USD: 0.008, PromptPerMillion: 10, CompletionPerMillion: 100}
	reply, err := client.CompleteWithinQuote(t.Context(), quote, quoteMessages("fixture"), 512)
	if err != nil || reply == nil || *attempts != 1 || *tokens != 91 {
		t.Fatalf("attempts=%d tokens=%d reply=%+v err=%v", *attempts, *tokens, reply, err)
	}
}

func TestQuoteBudgetRecordsOverrunAndBlocksNextCall(t *testing.T) {
	client, attempts, _ := quoteBudgetFixture(t, 0.10)
	var recorded []QuoteOverrun
	quote := &QuoteBudget{ID: "overrun", Model: "vendor/quoted", USD: 0.01, PromptPerMillion: 10, CompletionPerMillion: 100,
		RecordOverrun: func(_ context.Context, e QuoteOverrun) error { recorded = append(recorded, e); return nil }}
	reply, err := client.CompleteWithinQuote(t.Context(), quote, quoteMessages("fixture"), 512)
	if !errors.Is(err, ErrQuoteOverrun) || reply == nil || reply.Usage == nil || reply.Usage.Cost == nil ||
		*reply.Usage.Cost != 0.10 || len(recorded) != 1 || recorded[0].ActualUSD != 0.10 {
		t.Fatalf("reply=%+v event=%+v err=%v", reply, recorded, err)
	}
	if _, err := client.CompleteWithinQuote(t.Context(), quote, quoteMessages("again"), 512); !errors.Is(err, ErrQuoteOverrun) || *attempts != 1 {
		t.Fatalf("attempts=%d err=%v", *attempts, err)
	}
}

func quoteMessages(text string) []ai.Message {
	return []ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: text}}}}
}

func quoteBudgetFixture(t *testing.T, cost float64) (*Client, *int, *int) {
	t.Helper()
	attempts, tokens := 0, 0
	c, err := NewClient(Config{APIKey: "fixture", BaseURL: "https://openrouter.ai/api/v1", Model: "vendor/quoted",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			attempts++
			var body struct {
				MaxTokens int `json:"max_tokens"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			tokens = body.MaxTokens
			raw := fmt.Sprintf(`{"id":"m","model":"vendor/quoted","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":14,"completion_tokens":1,"cost":%g}}`, cost)
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}, nil
		})}})
	if err != nil {
		t.Fatal(err)
	}
	return c, &attempts, &tokens
}
