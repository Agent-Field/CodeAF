package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/stated"
)

const quotePinApproved, quotePinMoved = "deepseek/deepseek-v4.1-flash", "deepseek/deepseek-v4.1-pro"

// quotePinServer is a model API that lists the approved and the moved model
// at the same rates and counts every completion it is asked for.
func quotePinServer(t *testing.T) *atomic.Int32 {
	t.Helper()
	var sent atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/endpoints") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":{"endpoints":[{"pricing":{"prompt":"0.0000001","completion":"0.0000004"}}]}}`)
			return
		}
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			row := `{"id":%q,"name":%q,"context_length":131072,"pricing":{"prompt":"0.0000001","completion":"0.0000004"},"architecture":{"input_modalities":["text"],"output_modalities":["text"]}}`
			fmt.Fprintf(w, `{"data":[`+row+`,`+row+`]}`, quotePinApproved, "Flash", quotePinMoved, "Pro")
			return
		}
		var req struct {
			Model string `json:"model"`
		}
		if json.NewDecoder(r.Body).Decode(&req) == nil && req.Model != "" {
			sent.Add(1)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hello.\"}}]}\n\n"+
			"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.001}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	base := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = server.URL
	t.Cleanup(func() { factoryWorkstreamAgentBase = base })
	t.Setenv(home.EnvVar, t.TempDir())
	return &sent
}

func quotedWorkstreamTurn(t *testing.T, quote *provider.QuoteBudget) error {
	t.Helper()
	noKey := func() (config.Config, error) { return config.Config{}, config.ErrNoAPIKey }
	_, err := factoryWorkstreamAgent(nil, noKey)(t.Context(), serve.AgentTurn{Workstream: "ws_1", Name: "Quoted", Turn: "turn_1", Asker: "mia",
		Text: "Say hello.", Model: quote.Model, Quote: quote, Key: "sk-or-v1-organization", Dir: t.TempDir(), Door: &agentTestDoor{},
		Step: func(string, string, string, bool) {}})
	return err
}

func assertSaysGetANewQuote(t *testing.T, err error) {
	t.Helper()
	words, ok := stated.Words(err)
	if !ok || !strings.Contains(strings.ToLower(words), "new quote") {
		t.Fatalf("the refusal is %v (stated %q, %v); want a stated reason that asks for a new quote", err, words, ok)
	}
}

// AN APPROVED QUOTE IS NEVER MOVED ONTO ANOTHER MODEL. A quote approved on the
// host's one-model pin is dispatched after the pin moved: the dispatch is
// refused in words that ask for a new quote, nothing is sent, and the quote
// still names the model it was approved on.
func TestAWorkstreamDispatchRefusesWhenThePinMovedSinceItsQuote(t *testing.T) {
	sent := quotePinServer(t)
	resetFactoryParent(t, session.Config{Model: quotePinMoved, OneModel: true})

	quote := &provider.QuoteBudget{ID: "q_1", Model: quotePinApproved, USD: 1, StrictLimit: true}
	err := quotedWorkstreamTurn(t, quote)
	assertSaysGetANewQuote(t, err)
	if n := sent.Load(); n != 0 {
		t.Fatalf("a quote approved on %s sent %d completions after the pin moved to %s", quotePinApproved, n, quotePinMoved)
	}
	if quote.Model != quotePinApproved || quote.USD != 1 || quote.PromptPerMillion != 0 || quote.CompletionPerMillion != 0 {
		t.Fatalf("the approved quote was rewritten to %q at %v/%v per million, ceiling %v; want %s as approved",
			quote.Model, quote.PromptPerMillion, quote.CompletionPerMillion, quote.USD, quotePinApproved)
	}
}

// STORED PRICING IS IMMUTABLE. A quote that carries the rates it was approved
// under keeps them: when the model's live rates differ, the dispatch is
// refused in words that ask for a new quote, and the recorded rates stand.
func TestAnApprovedQuotesRecordedRatesAreNeverOverwrittenAtDispatch(t *testing.T) {
	sent := quotePinServer(t)
	resetFactoryParent(t, session.Config{})

	quote := &provider.QuoteBudget{ID: "q_2", Model: quotePinApproved, USD: 1, StrictLimit: true,
		PromptPerMillion: 0.05, CompletionPerMillion: 0.2}
	err := quotedWorkstreamTurn(t, quote)
	assertSaysGetANewQuote(t, err)
	if n := sent.Load(); n != 0 {
		t.Fatalf("a quote whose rates moved sent %d completions", n)
	}
	if quote.Model != quotePinApproved || quote.PromptPerMillion != 0.05 || quote.CompletionPerMillion != 0.2 || quote.USD != 1 {
		t.Fatalf("the approved quote's pricing was overwritten: %q at %v/%v per million, ceiling %v; want %s at 0.05/0.2, ceiling 1",
			quote.Model, quote.PromptPerMillion, quote.CompletionPerMillion, quote.USD, quotePinApproved)
	}
}

// planningPinDoor answers the project source key once, when the turn starts,
// and refuses every later ask: the planning call asks it again at its route
// gate, just before a body would leave for the provider, so a second ask is a
// dispatch.
type planningPinDoor struct {
	agentTestDoor
	asks atomic.Int32
}

var errPlanningDispatched = errors.New("the planning call reached its route gate")

func (d *planningPinDoor) ProjectSourceSessionKey(context.Context) (string, error) {
	if d.asks.Add(1) > 1 {
		return "", errPlanningDispatched
	}
	return "scope", nil
}

// A PLANNING QUOTE IS SPENT ONLY ON THE MODEL IT PRICED. Afi's planning quote
// was reserved on the pin it was approved under; the pin moved before the call
// went out. The call is refused in words that ask for a new quote and never
// reaches the provider's route gate.
func TestAfiPlanningRefusesWhenThePinMovedSinceItsQuote(t *testing.T) {
	base := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = ""
	t.Cleanup(func() { factoryWorkstreamAgentBase = base })
	t.Setenv("CODEAF_BASE_URL", "")
	t.Setenv(home.EnvVar, t.TempDir())
	if err := catalog.Remember(catalog.Options{Dir: home.Dir(), BaseURL: config.DefaultBaseURL, Now: time.Now}, []catalog.Model{
		{ID: quotePinApproved, PromptPrice: 0.0000001, CompletionPrice: 0.0000004},
		{ID: quotePinMoved, PromptPrice: 0.0000001, CompletionPrice: 0.0000004},
	}); err != nil {
		t.Fatal(err)
	}
	resetFactoryParent(t, session.Config{Model: quotePinMoved, OneModel: true})

	door := &planningPinDoor{}
	planning := &store.AfiPlanningQuote{ID: "afi_plan_1", WS: "ws_1", Person: "mia", Model: quotePinApproved, USD: .25,
		Expires: time.Now().Add(2 * time.Minute)}
	var mu sync.Mutex
	var steps []string
	noKey := func() (config.Config, error) { return config.Config{}, config.ErrNoAPIKey }
	end, err := factoryWorkstreamAgent(nil, noKey)(t.Context(), serve.AgentTurn{Workstream: "ws_1", Name: "Planning", Turn: "turn_1", Asker: "mia",
		Text: "Plan the webhook retry work.", Model: planning.Model, Planning: planning, Key: "sk-or-v1-organization", Dir: t.TempDir(), Door: door,
		Step: func(_, text, _ string, _ bool) { mu.Lock(); steps = append(steps, text); mu.Unlock() }})
	if errors.Is(err, errPlanningDispatched) || door.asks.Load() > 1 {
		t.Fatalf("a planning quote approved on %s went to the route gate after the pin moved to %s", quotePinApproved, quotePinMoved)
	}
	assertSaysGetANewQuote(t, err)
	if end.USD != 0 || len(steps) != 0 || planning.Model != quotePinApproved || planning.USD != .25 {
		t.Fatalf("a refused planning call spent %v, answered %q and left the quote at %s, %v", end.USD, steps, planning.Model, planning.USD)
	}
}

// A FOLLOW SUMMARY IS SPENT ONLY ON THE PRICING ITS QUOTE WAS APPROVED UNDER.
// The summary's quote names the model it priced; when the pin moved since, or
// when the quote recorded rates that are no longer the model's, the call is
// refused in words that ask for a new quote and the quote is left as approved.
// The context is closed, so even code that let the call through could not
// reach a provider.
func TestAFollowSummaryRefusesWhenThePinOrItsRatesMovedSinceItsQuote(t *testing.T) {
	base := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = ""
	t.Cleanup(func() { factoryWorkstreamAgentBase = base })
	t.Setenv("CODEAF_BASE_URL", "")
	t.Setenv(home.EnvVar, t.TempDir())
	if err := catalog.Remember(catalog.Options{Dir: home.Dir(), BaseURL: config.DefaultBaseURL, Now: time.Now}, []catalog.Model{
		{ID: quotePinApproved, PromptPrice: 0.0000001, CompletionPrice: 0.0000004},
		{ID: quotePinMoved, PromptPrice: 0.0000001, CompletionPrice: 0.0000004},
	}); err != nil {
		t.Fatal(err)
	}
	summarize := func(quote *provider.QuoteBudget) (string, float64, error) {
		ctx, cancel := context.WithCancel(provider.WithQuoteBudget(t.Context(), quote))
		cancel()
		_, served, usd, err := factoryFollowSummary(ctx, home.Dir(), "sk-or-v1-organization", quote.Model, "Retry failed webhooks with backoff.", quote.USD)
		return served, usd, err
	}

	resetFactoryParent(t, session.Config{Model: quotePinMoved, OneModel: true})
	moved := &provider.QuoteBudget{ID: "summary_1", Model: quotePinApproved, USD: .05, StrictLimit: true}
	served, usd, err := summarize(moved)
	assertSaysGetANewQuote(t, err)
	if served != "" || usd != 0 || moved.Model != quotePinApproved || moved.PromptPerMillion != 0 || moved.CompletionPerMillion != 0 {
		t.Fatalf("a summary quoted on %s after the pin moved to %s served %q for %v and left the quote at %q, %v/%v per million",
			quotePinApproved, quotePinMoved, served, usd, moved.Model, moved.PromptPerMillion, moved.CompletionPerMillion)
	}

	resetFactoryParent(t, session.Config{})
	recorded := &provider.QuoteBudget{ID: "summary_2", Model: quotePinApproved, USD: .05, StrictLimit: true,
		PromptPerMillion: 0.05, CompletionPerMillion: 0.2}
	served, usd, err = summarize(recorded)
	assertSaysGetANewQuote(t, err)
	if served != "" || usd != 0 || recorded.Model != quotePinApproved || recorded.PromptPerMillion != 0.05 || recorded.CompletionPerMillion != 0.2 {
		t.Fatalf("a summary whose quote recorded 0.05/0.2 per million served %q for %v and left it at %q, %v/%v",
			served, usd, recorded.Model, recorded.PromptPerMillion, recorded.CompletionPerMillion)
	}
}
