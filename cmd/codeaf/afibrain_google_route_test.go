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
	const idle = "Afi is paused: its model is not on OpenRouter or on your own computer, so your Gmail and Calendar never leave for a provider that may keep or train on them."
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

// C1, C2, C5, C9: The Afi brain runs on any OpenRouter model (including DeepSeek
// V4.1 Flash) and sends provider.zdr = true and provider.data_collection = "deny";
// a direct provider route still pauses with AfiIdle and refuses at the completer.
func TestAfiBrainOpenRouterAnyModelAndZDR(t *testing.T) {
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
	if err != nil || status.Idle != "" || calls != 1 {
		t.Fatalf("C1 DeepSeek on OpenRouter: status %+v, err %v, steps %d", status, err, calls)
	}

	// C5: Completer still refuses a direct provider route with AfiIdle.
	directCompleter := &afiCompleter{
		route: func(ctx context.Context) (afiRoute, error) {
			r, err := afiTestRoute(ctx)
			r.Client.SourceID, r.Client.Direct = "deepseek", true
			r.Client.BaseURL = "https://api.deepseek.com/v1"
			r.Client.Model = "deepseek-chat"
			return r, err
		},
		room: func(float64) error {
			t.Fatal("C5 direct route reached spend admission")
			return nil
		},
		send: func(context.Context, afiRoute, *provider.QuoteBudget, []ai.Message, int, *ai.ResponseFormat) (*ai.Response, error) {
			t.Fatal("C5 direct route reached provider")
			return nil, nil
		},
	}
	if _, _, err := directCompleter.Text(t.Context(), wire.TextRequest{User: "mail", MaxTokens: 100}); err == nil || err.Error() != googleroute.AfiIdle {
		t.Fatalf("C5 direct completer err = %v, want AfiIdle", err)
	}

	// C2: afiProviderSend on DeepSeek via OpenRouter writes provider.zdr = true and data_collection = "deny".
	var sentBody []byte
	r, err := afiTestRoute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	r.Client = provider.Config{
		SourceID: modelsource.DefaultID,
		APIKey:   "sk-or-test-key",
		BaseURL:  "https://openrouter.ai/api/v1",
		Model:    "deepseek/deepseek-v4.1-flash",
		Routing:  provider.StaticRouting(provider.RoutingSimple),
		HTTPClient: &http.Client{Transport: afiRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodGet {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"data":{"endpoints":[{"provider_name":"Atlas","pricing":{"prompt":"0.000000051","completion":"0.00000048"}}]}}`)),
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
				Body:       io.NopCloser(strings.NewReader(`{"model":"deepseek/deepseek-v4.1-flash","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":2,"cost":0.00001}}`)),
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
		t.Fatalf("C2 afiProviderSend failed: %v", err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(sentBody, &decoded); err != nil {
		t.Fatalf("C2 invalid request body %q: %v", sentBody, err)
	}
	var prefs map[string]json.RawMessage
	if err := json.Unmarshal(decoded["provider"], &prefs); err != nil {
		t.Fatalf("C2 missing provider object: %s", sentBody)
	}
	if string(prefs["zdr"]) != "true" || string(prefs["data_collection"]) != `"deny"` {
		t.Fatalf("C2 provider = %s, want zdr=true and data_collection=deny", decoded["provider"])
	}
}
