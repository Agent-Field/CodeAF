package triage

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/provider"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type routerFake struct {
	mu     sync.Mutex
	bodies []map[string]any
	paths  []string
	cost   string
}

func (f *routerFake) client(t *testing.T) *http.Client {
	return &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Path)
		reply := func(body string) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
		if r.Method == http.MethodGet {
			return reply(`{"data":{"endpoints":[{"pricing":{"prompt":"0.000000051","completion":"0.00000048"}}]}}`)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		f.bodies = append(f.bodies, body)
		usage := `"usage":{"prompt_tokens":900,"completion_tokens":80` + f.cost + `}`
		return reply(`{"id":"gen-1","model":"` + testRates.Model + `","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{\"kind\":\"travel\"}"}}],` + usage + `}`)
	})}
}

func TestProviderCompleterSendsAQuotedSchemaRequest(t *testing.T) {
	fake := &routerFake{cost: `,"cost":0.0000843`}
	p := ProviderCompleter{Config: provider.Config{APIKey: "fixture-key", BaseURL: "https://openrouter.ai/api/v1", Model: "some/other-model", HTTPClient: fake.client(t)}, Price: testRates}
	req := BuildRequest(cancelMail(), []Candidate{trip()}, nil)
	raw, u, err := p.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"kind":"travel"}` || u.Model != testRates.Model || u.InTokens != 900 || u.OutTokens != 80 || u.CostUSD != 0.0000843 {
		t.Fatalf("raw=%s usage=%+v", raw, u)
	}
	if len(fake.bodies) != 1 {
		t.Fatalf("%d completions sent; paths %v", len(fake.bodies), fake.paths)
	}
	body := fake.bodies[0]
	if body["model"] != testRates.Model {
		t.Fatalf("model %v, want the priced %s", body["model"], testRates.Model)
	}
	if mt, _ := body["max_tokens"].(float64); mt <= 0 || int(mt) > req.MaxTokens {
		t.Fatalf("max_tokens %v over %d", body["max_tokens"], req.MaxTokens)
	}
	format, _ := body["response_format"].(map[string]any)
	schema, _ := format["json_schema"].(map[string]any)
	if format["type"] != "json_schema" || schema["name"] != req.SchemaName || schema["schema"] == nil {
		t.Fatalf("response_format %+v", body["response_format"])
	}
	prefs, _ := body["provider"].(map[string]any)
	if prefs["max_price"] == nil || prefs["allow_fallbacks"] != false {
		t.Fatalf("the triage call is not price-capped: %+v", prefs)
	}
	text, _ := json.Marshal(body)
	if strings.Contains(string(text), "fixture-key") {
		t.Fatal("the key is in the request body")
	}
}

func TestProviderCompleterRefusesAnUnconfirmedCharge(t *testing.T) {
	fake := &routerFake{}
	p := ProviderCompleter{Config: provider.Config{APIKey: "fixture-key", BaseURL: "https://openrouter.ai/api/v1", HTTPClient: fake.client(t)}, Price: testRates}
	_, _, err := p.Complete(context.Background(), BuildRequest(cancelMail(), nil, nil))
	if err == nil {
		t.Fatal("a reply with no confirmed cost was accepted")
	}
	if strings.Contains(err.Error(), "fixture-key") {
		t.Fatal("the key is in the error")
	}
}

func TestProviderCompleterRefusesANonRouterRoute(t *testing.T) {
	fake := &routerFake{cost: `,"cost":0.00001`}
	p := ProviderCompleter{Config: provider.Config{APIKey: "fixture-key", BaseURL: "https://example.test/v1", HTTPClient: fake.client(t)}, Price: testRates}
	if _, _, err := p.Complete(context.Background(), BuildRequest(cancelMail(), nil, nil)); err == nil {
		t.Fatal("an unquotable route was used")
	}
	if len(fake.bodies) != 0 {
		t.Fatal("a completion was sent on an unquotable route")
	}
}

// A provider completer with no price sends nothing.
func TestProviderCompleterRefusesWithoutAPrice(t *testing.T) {
	fake := &routerFake{cost: `,"cost":0.00001`}
	p := ProviderCompleter{Config: provider.Config{APIKey: "fixture-key", BaseURL: "https://openrouter.ai/api/v1", HTTPClient: fake.client(t)}}
	if _, _, err := p.Complete(context.Background(), BuildRequest(cancelMail(), nil, nil)); !errors.Is(err, ErrUnpriced) || len(fake.paths) != 0 {
		t.Fatalf("an unpriced completer: err=%v requests=%v", err, fake.paths)
	}
}
