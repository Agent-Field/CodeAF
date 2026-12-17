package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/googleroute"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/session"
)

// C5: The same live route decides whether the clock polls and whether status shows an idle reason.
func TestAfiClockAndStatusFollowTheGoogleRoute(t *testing.T) {
	appDayProfile(t)
	t.Setenv("CODEAF_BASE_URL", "https://api.example.com/v1")
	calls := 0
	clock := afiClock{
		RouteNow: afiRouteNow,
		Now:      time.Now,
		Step: func(context.Context, time.Time) (wire.StepResult, error) {
			calls++
			return wire.StepResult{}, nil
		},
	}
	brain := afiLiveStatusBrain{Brain: afiStatusBrain{}, route: afiRouteNow}
	clock.step(t.Context())
	const idle = "Afi is paused: its model is not a Claude, GPT or Gemini model through OpenRouter, or a model on your own computer, so your Gmail and Calendar never leave for a provider that may train on them."
	status, err := brain.Status(t.Context(), ab.ScopePersonal)
	if err != nil || status.Idle != idle || calls != 0 {
		t.Fatalf("unsafe route: status %+v, err %v, steps %d", status, err, calls)
	}
	t.Setenv("CODEAF_BASE_URL", "http://localhost:11434/v1")
	clock.step(t.Context())
	status, err = brain.Status(t.Context(), ab.ScopePersonal)
	if err != nil || status.Idle != "" || calls != 1 {
		t.Fatalf("safe route: status %+v, err %v, steps %d", status, err, calls)
	}
}

// C5: A direct route is refused even if a caller reaches the completer without the clock.
func TestAfiCompleterRefusesAnUnsafeRoute(t *testing.T) {
	completer := &afiCompleter{
		route: func(ctx context.Context) (afiRoute, error) {
			route, err := afiTestRoute(ctx)
			route.Client.SourceID, route.Client.Direct = "deepseek", true
			return route, err
		},
		room: func(float64) error {
			t.Fatal("unsafe route reached spend admission")
			return nil
		},
		send: func(context.Context, afiRoute, *provider.QuoteBudget, []ai.Message, int, *ai.ResponseFormat) (*ai.Response, error) {
			t.Fatal("unsafe route reached the provider")
			return nil, nil
		},
	}
	if text, cost, err := completer.Text(t.Context(), wire.TextRequest{User: "mail", MaxTokens: 100}); err == nil || text != "" || cost != 0 {
		t.Fatalf("unsafe completion = %q, %f, %v", text, cost, err)
	}
}

// C5: While Afi mail triage is off nothing polls Google, so status names no idle reason;
// once it is on, an unsafe route is named.
func TestAfiStatusNamesNoIdleReasonWhileMailTriageIsOff(t *testing.T) {
	triage := false
	host := &afiHost{
		watching: func() bool { return triage },
		routeNow: func() (string, bool) { return "deepseek-chat", false },
	}
	route := host.statusRoute()
	if model, safe := route(); !safe || model != "deepseek-chat" {
		t.Fatalf("triage off: model %q, safe %v", model, safe)
	}
	triage = true
	if _, safe := route(); safe {
		t.Fatal("triage on: an unsafe route still read as safe")
	}
}

type afiRoundTripFunc func(*http.Request) (*http.Response, error)

func (f afiRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// C8: The Afi brain goes idle with AfiIdle on a disallowed OpenRouter model,
// and on an allowed OpenRouter model its requests carry provider.zdr = true.
func TestAfiBrainAllowlistAndZDR(t *testing.T) {
	appDayProfile(t)
	t.Cleanup(session.CloseUsage)
	t.Setenv("CODEAF_BASE_URL", "https://openrouter.ai/api/v1")
	t.Setenv("CODEAF_MODEL", "deepseek/deepseek-v4.1-flash")

	calls := 0
	clock := afiClock{
		RouteNow: afiRouteNow,
		Now:      time.Now,
		Step: func(context.Context, time.Time) (wire.StepResult, error) {
			calls++
			return wire.StepResult{}, nil
		},
	}
	brain := afiLiveStatusBrain{Brain: afiStatusBrain{}, route: afiRouteNow}
	clock.step(t.Context())
	status, err := brain.Status(t.Context(), ab.ScopePersonal)
	if err != nil || status.Idle != googleroute.AfiIdle || calls != 0 {
		t.Fatalf("C8 disallowed OpenRouter model: status %+v, err %v, steps %d", status, err, calls)
	}

	// Completer refuses a disallowed OpenRouter model directly with AfiIdle.
	disallowedCompleter := &afiCompleter{
		route: func(ctx context.Context) (afiRoute, error) {
			r, err := afiTestRoute(ctx)
			r.Client.Model = "deepseek/deepseek-v4.1-flash"
			return r, err
		},
		room: func(float64) error {
			t.Fatal("C8 disallowed model reached spend admission")
			return nil
		},
		send: func(context.Context, afiRoute, *provider.QuoteBudget, []ai.Message, int, *ai.ResponseFormat) (*ai.Response, error) {
			t.Fatal("C8 disallowed model reached provider")
			return nil, nil
		},
	}
	if _, _, err := disallowedCompleter.Text(t.Context(), wire.TextRequest{User: "mail", MaxTokens: 100}); err == nil || err.Error() != googleroute.AfiIdle {
		t.Fatalf("C8 disallowed completer err = %v, want AfiIdle", err)
	}

	// Allowed OpenRouter model: clock runs, status is not idle, and afiProviderSend writes provider.zdr = true.
	t.Setenv("CODEAF_MODEL", "google/gemini-3.5-flash")
	clock.step(t.Context())
	status, err = brain.Status(t.Context(), ab.ScopePersonal)
	if err != nil || status.Idle != "" || calls != 1 {
		t.Fatalf("C8 allowed OpenRouter model: status %+v, err %v, steps %d", status, err, calls)
	}

	var sentBody []byte
	r, err := afiTestRoute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	r.Client = provider.Config{
		SourceID: modelsource.DefaultID,
		APIKey:   "sk-or-test-key",
		BaseURL:  "https://openrouter.ai/api/v1",
		Model:    "google/gemini-3.5-flash",
		Routing:  provider.StaticRouting(provider.RoutingSimple),
		HTTPClient: &http.Client{Transport: afiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodGet {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"data":{"endpoints":[{"provider_name":"Google","pricing":{"prompt":"0.000000051","completion":"0.00000048"}}]}}`)),
					Request:    req,
				}, nil
			}
			var readErr error
			sentBody, readErr = io.ReadAll(req.Body)
			if readErr != nil {
				return nil, readErr
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"model":"google/gemini-3.5-flash","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":2,"cost":0.00001}}`)),
				Request:    req,
			}, nil
		})},
	}
	messages := []ai.Message{judgeMessage("system", "sys"), judgeMessage("user", "mail")}
	quote, err := afiQuote(r, messages, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := afiProviderSend(t.Context(), r, quote, messages, 100, nil); err != nil {
		t.Fatalf("C8 afiProviderSend failed: %v", err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(sentBody, &decoded); err != nil {
		t.Fatalf("C8 invalid request body %q: %v", sentBody, err)
	}
	var prefs map[string]json.RawMessage
	if err := json.Unmarshal(decoded["provider"], &prefs); err != nil {
		t.Fatalf("C8 missing provider object: %s", sentBody)
	}
	if string(prefs["zdr"]) != "true" || string(prefs["data_collection"]) != `"deny"` {
		t.Fatalf("C8 provider = %s, want zdr=true and data_collection=deny", decoded["provider"])
	}
}
