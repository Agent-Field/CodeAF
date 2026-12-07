package main

import (
	"context"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/provider"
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
	const idle = "Afi is paused: its model route is not OpenRouter or a model on your own computer, so your Gmail and Calendar never leave for a provider that may train on them."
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
