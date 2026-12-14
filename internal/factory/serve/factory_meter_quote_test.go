package serve

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/jobctx"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/provider/modelapi"
)

const retryRates = `{"data":{"endpoints":[{"pricing":{"prompt":"0.00001","completion":"0.0001"}}]}}`

// Reserve the https scheme for the scripted upstream before the transport
// tries to register its own HTTP/2 handler.
func factoryQuoteProxy(upstream http.RoundTripper) *http.Transport {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	proxy := &http.Transport{Protocols: protocols}
	proxy.RegisterProtocol("https", upstream)
	return proxy
}

func TestFactoryDoorQuotedCompletion(t *testing.T) {
	const model = "vendor/quoted"
	var sends atomic.Int32
	upstream := roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer "+testFactoryKey || r.URL.Host != "openrouter.ai" {
			t.Error("the upstream request did not use the organization's OpenRouter access")
		}
		body := retryRates
		if r.Method == http.MethodPost {
			n := sends.Add(1)
			var call struct {
				Model     string
				MaxTokens int `json:"max_tokens"`
				Stream    bool
				Provider  struct {
					MaxPrice map[string]float64 `json:"max_price"`
					Require  bool               `json:"require_parameters"`
					Fallback *bool              `json:"allow_fallbacks"`
				}
			}
			err := json.NewDecoder(r.Body).Decode(&call)
			p := call.Provider
			request, ok := p.MaxPrice["request"]
			if err != nil || call.Model != model || call.Stream || call.MaxTokens != 71 || !p.Require || p.Fallback == nil || *p.Fallback || !ok || request != 0 || p.MaxPrice["prompt"] != 10 || p.MaxPrice["completion"] != 100 {
				t.Errorf("upstream quote = %+v (%v)", call, err)
			}
			body = `{"id":"gen-quote","model":"vendor/quoted","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":14,"completion_tokens":1,"cost":0.0075}}`
			if n > 1 {
				body = strings.Replace(body, `,"cost":0.0075`, "", 1)
			}
		} else if r.URL.Path != "/api/v1/models/vendor/quoted/endpoints" {
			t.Errorf("unexpected lookup %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	rg := newFactoryRig(t)
	rg.cfg.FactoryMeter.Upstream = catalog.DefaultBaseURL
	rg.cfg.FactoryMeter.ModelPrice = func(string) (float64, float64, bool) { return .00001, .0001, true }
	rg.cfg.FactoryMeter.CompleterFor = func(base, key string) func(string) modelapi.Completer {
		return func(model string) modelapi.Completer {
			c, err := provider.NewClient(provider.Config{APIKey: key, BaseURL: base, Model: model, HTTPClient: &http.Client{Transport: upstream}})
			if err != nil {
				t.Error(err)
				return nil
			}
			return c
		}
	}
	restartAccessOrg(t, rg.wsOrg)
	rg.h.config.FactoryMeter.state.proxy = factoryQuoteProxy(upstream)
	rg.grant(t, api.FactoryModelGrant{Job: 12, Step: "write", Repo: "acme/api", StartedBy: "sam", Services: []string{FactoryRunner}, BudgetUSD: 1})
	door := httptest.NewServer(rg.h)
	defer door.Close()
	runner, err := provider.NewClient(provider.Config{APIKey: testRunnerToken, BaseURL: door.URL + api.FactoryModelPath, Model: model})
	if err != nil {
		t.Fatal(err)
	}
	ctx := jobctx.With(t.Context(), 12)
	q := &provider.QuoteBudget{ID: "retry", Model: model, USD: .008, StrictLimit: true, UseClientRates: true}
	messages := []ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "fixture"}}}}
	reply, err := runner.CompleteWithMessages(provider.WithQuoteBudget(ctx, q), messages, ai.WithMaxTokens(512))
	if err != nil || reply == nil || reply.Text() != "ok" || reply.Usage == nil || reply.Usage.Cost == nil || *reply.Usage.Cost != .0075 || reply.Usage.PromptTokens != 14 || reply.Usage.CompletionTokens != 1 {
		t.Fatalf("quoted reply = %+v, %v", reply, err)
	}
	if _, err := runner.CompleteWithinQuote(ctx, q, messages, 512); !errors.Is(err, provider.ErrQuotePrompt) || sends.Load() != 1 {
		t.Fatalf("second call = %v, sends = %d", err, sends.Load())
	}
	calls, err := rg.st.FactoryJobCalls(12)
	if err != nil || len(calls) != 1 || calls[0].CostUSD != .0075 {
		t.Fatalf("ledger = %+v, %v", calls, err)
	}
	missing := &provider.QuoteBudget{ID: "missing", Model: model, USD: .008, StrictLimit: true, UseClientRates: true}
	for range 2 {
		if _, err := runner.CompleteWithinQuote(ctx, missing, messages, 512); !errors.Is(err, provider.ErrQuoteUnconfirmed) || sends.Load() != 2 {
			t.Fatalf("unconfirmed charge = %v, sends = %d", err, sends.Load())
		}
	}
}

func TestFactoryDoorRequiresQuoteCapability(t *testing.T) {
	var lookups, sends atomic.Int32
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			lookups.Add(1)
			io.WriteString(w, retryRates)
			return
		}
		sends.Add(1)
	}))
	defer door.Close()
	runner, err := provider.NewClient(provider.Config{APIKey: testRunnerToken, BaseURL: door.URL + api.FactoryModelPath, Model: "vendor/quoted"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := jobctx.With(t.Context(), 12)
	q := &provider.QuoteBudget{ID: "retry", Model: "vendor/quoted", USD: 1, UseClientRates: true, StrictLimit: true}
	_, err = runner.CompleteWithinQuote(ctx, q, []ai.Message{{Role: "user"}}, 100)
	if !errors.Is(err, provider.ErrQuoteUnsupported) || lookups.Load() != 1 || sends.Load() != 0 {
		t.Fatalf("lookups = %d, sends = %d, err = %v", lookups.Load(), sends.Load(), err)
	}
}

func TestFactoryDoorDoesNotRelayUpstreamQuoteCapability(t *testing.T) {
	rg := newFactoryRig(t)
	rg.cfg.FactoryMeter.Upstream = "https://custom.example/v1"
	restartAccessOrg(t, rg.wsOrg)
	rg.h.config.FactoryMeter.state.proxy = factoryQuoteProxy(roundTrip(func(*http.Request) (*http.Response, error) {
		h := http.Header{}
		h.Set(provider.FactoryQuoteHeader, provider.FactoryQuoteVersion)
		return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(retryRates))}, nil
	}))
	res := rg.send(testRunnerToken, "GET", api.FactoryModelPath+"/models/vendor/quoted/endpoints", nil)
	if res.Code != 200 || res.Header().Get(provider.FactoryQuoteHeader) != "" {
		t.Fatalf("custom upstream capability: %d %v", res.Code, res.Header())
	}
}
