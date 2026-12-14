package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/factory"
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

const doorModel = "vendor/quoted"

type quoteRig struct {
	*factoryRig
	upstream http.RoundTripper
	sends    atomic.Int32
}

func newQuoteRig(t *testing.T, post func(*http.Request)) *quoteRig {
	t.Helper()
	qr := &quoteRig{}
	upstream := roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer "+testFactoryKey || r.URL.Host != "openrouter.ai" {
			t.Error("the upstream request did not use the organization's OpenRouter access")
		}
		body := retryRates
		if r.Method == http.MethodPost {
			n := qr.sends.Add(1)
			if post != nil {
				post(r)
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
	rg.cfg.GitHubClientID, rg.cfg.GitHubHTTPClient = "client", (&fakeGitHub{t: t}).client()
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
	rg.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .005, nil }
	qr.factoryRig, qr.upstream = rg, upstream
	qr.restart(t)
	return qr
}

func (rg *quoteRig) restart(t *testing.T) {
	restartAccessOrg(t, rg.wsOrg)
	rg.h.config.FactoryMeter.state.proxy = factoryQuoteProxy(rg.upstream)
}

func (rg *quoteRig) approve(t *testing.T, action string) (int, string) {
	t.Helper()
	stage := factory.Stage{Name: "proof", Kind: factory.StageChat, On: true}
	phase := factory.Phase{Name: stage.Name, Kind: stage.Kind, State: factory.PhaseDone, Round: 1}
	item := factory.Item{Title: "Proof", Repo: "acme/api", Assignee: "abir", State: factory.StateLanded, Cap: 4, Stages: []factory.Stage{stage}}
	if action == "retry" {
		item.State = factory.StateNew
		item.Failure = &factory.Failure{Step: stage.Name, Code: factory.CodeToolError, Detail: "provider failed"}
		phase.State, phase.Failure = factory.PhaseFailed, item.Failure
	}
	item.Stream = &factory.Stream{Phases: []factory.Phase{phase}}
	job, err := rg.st.Create(item)
	if err != nil {
		t.Fatal(err)
	}
	_, rev, err := rg.st.GetWithRevision(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/v1/jobs/%d/%s", job.ID, action)
	input := map[string]any{"rev": rev, "model": doorModel, "cap_usd": .008}
	if action == "proof/send-back" {
		input["words"] = "show the test"
	}
	var q api.TaskRetryEstimate
	rg.do(t, "abir", "POST", path+"/estimate", -1, input, 200, &q)
	input["quote_id"] = q.QuoteID
	rg.do(t, "abir", "POST", path, -1, input, 200, nil)
	rg.grant(t, api.FactoryModelGrant{Job: job.ID, Step: "proof", Repo: job.Repo, StartedBy: "abir", Services: []string{FactoryRunner}, BudgetUSD: 4})
	return job.ID, q.QuoteID
}

// Send an oversized request directly, without any runner-side checks.
func (rg *quoteRig) raw(job int, id, model, path string, stream bool) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"fixture"}],"max_tokens":512,"stream":%t,"provider":{"max_price":{"prompt":1,"completion":2,"request":0}}}`, model, stream)
	r := httptest.NewRequest("POST", api.FactoryModelPath+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+testRunnerToken)
	r.Header.Set(provider.FactoryJobHeader, strconv.Itoa(job))
	if path == provider.FactoryQuotePath {
		r.Header.Set("X-Codeaf-Factory-Quote-ID", id)
		r.Header.Set("X-Codeaf-Factory-Quote-USD", "2")
	}
	w := httptest.NewRecorder()
	rg.h.ServeHTTP(w, r)
	return w
}

func TestFactoryDoorBoundsForgedQuote(t *testing.T) {
	rg := newQuoteRig(t, func(r *http.Request) {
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
		if err != nil || call.Model != doorModel || call.Stream || call.MaxTokens != 71 || !p.Require || p.Fallback == nil || *p.Fallback || !ok || request != 0 || p.MaxPrice["prompt"] != 10 || p.MaxPrice["completion"] != 100 {
			t.Errorf("upstream quote = %+v (%v)", call, err)
		}
	})
	job, id := rg.approve(t, "proof/send-back")
	// A later catalog price must not replace the approved rates.
	rg.cfg.FactoryMeter.ModelPrice = func(string) (float64, float64, bool) { return .000001, .000002, true }
	rg.restart(t)
	if w := rg.raw(job, id, doorModel, provider.FactoryQuotePath, false); w.Code != 200 || rg.sends.Load() != 1 {
		t.Fatalf("quoted request: %d %s", w.Code, w.Body)
	}
}

func TestFactoryDoorRequiresMatchingApproval(t *testing.T) {
	rg := newQuoteRig(t, nil)
	job, id := rg.approve(t, "proof/send-back")
	other, _ := rg.approve(t, "proof/send-back")
	for _, tc := range []struct {
		job       int
		id, model string
	}{
		{job, "", doorModel}, {job, "wrong", doorModel}, {other, id, doorModel}, {job, id, "vendor/other"},
	} {
		if w := rg.raw(tc.job, tc.id, tc.model, provider.FactoryQuotePath, false); w.Code < 400 || rg.sends.Load() != 0 {
			t.Errorf("mismatch %+v: %d, sends=%d", tc, w.Code, rg.sends.Load())
		}
	}
}

func TestFactoryDoorRejectsOrdinaryQuotedJobCalls(t *testing.T) {
	rg := newQuoteRig(t, nil)
	job, _ := rg.approve(t, "proof/send-back")
	for _, stream := range []bool{false, true} {
		if w := rg.raw(job, "", doorModel, hostedCompletionPath, stream); w.Code < 400 || rg.sends.Load() != 0 {
			t.Errorf("stream=%v: %d, sends=%d", stream, w.Code, rg.sends.Load())
		}
	}
}

func TestFactoryDoorSharesReservationAndRestoresSpend(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	rg := newQuoteRig(t, func(*http.Request) {
		if first.CompareAndSwap(false, true) {
			close(entered)
			<-release
		}
	})
	job, id := rg.approve(t, "proof/send-back")
	result := make(chan int, 1)
	go func() { result <- rg.raw(job, id, doorModel, provider.FactoryQuotePath, false).Code }()
	select {
	case <-entered:
	case code := <-result:
		t.Fatalf("first call refused: %d", code)
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("no first call")
	}
	second := rg.raw(job, id, doorModel, provider.FactoryQuotePath, false)
	close(release)
	if code := <-result; code != 200 || second.Code < 400 || rg.sends.Load() != 1 {
		t.Errorf("concurrent results: %d %d, sends=%d", code, second.Code, rg.sends.Load())
	}
	rg.restart(t)
	if w := rg.raw(job, id, doorModel, provider.FactoryQuotePath, false); w.Code < 400 || rg.sends.Load() != 1 {
		t.Fatalf("reused settled balance after restart: %d, sends=%d", w.Code, rg.sends.Load())
	}
}

func TestFactoryDoorQuotedCompletion(t *testing.T) {
	rg := newQuoteRig(t, nil)
	job, id := rg.approve(t, "retry")
	door := httptest.NewServer(rg.h)
	defer door.Close()
	runner, err := provider.NewClient(provider.Config{APIKey: testRunnerToken, BaseURL: door.URL + api.FactoryModelPath, Model: doorModel})
	if err != nil {
		t.Fatal(err)
	}
	ctx := jobctx.With(t.Context(), job)
	q := &provider.QuoteBudget{ID: id, Model: doorModel, USD: .008, StrictLimit: true, UseClientRates: true}
	messages := []ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "fixture"}}}}
	reply, err := runner.CompleteWithMessages(provider.WithQuoteBudget(ctx, q), messages, ai.WithMaxTokens(512))
	if err != nil || reply == nil || reply.Text() != "ok" || reply.Usage == nil || reply.Usage.Cost == nil || *reply.Usage.Cost != .0075 || reply.Usage.PromptTokens != 14 || reply.Usage.CompletionTokens != 1 {
		t.Fatalf("quoted reply = %+v, %v", reply, err)
	}
	if _, err := runner.CompleteWithinQuote(ctx, q, messages, 512); !errors.Is(err, provider.ErrQuotePrompt) || rg.sends.Load() != 1 {
		t.Fatalf("second call = %v, sends = %d", err, rg.sends.Load())
	}
	calls, err := rg.st.FactoryJobCalls(job)
	if err != nil || len(calls) != 1 || calls[0].CostUSD != .0075 {
		t.Fatalf("ledger = %+v, %v", calls, err)
	}
	job, id = rg.approve(t, "proof/send-back")
	missing := &provider.QuoteBudget{ID: id, Model: doorModel, USD: .008, StrictLimit: true, UseClientRates: true}
	if _, err := runner.CompleteWithinQuote(jobctx.With(t.Context(), job), missing, messages, 512); !errors.Is(err, provider.ErrQuoteUnconfirmed) || rg.sends.Load() != 2 {
		t.Fatalf("unconfirmed charge = %v, sends = %d", err, rg.sends.Load())
	}
	rg.restart(t)
	if w := rg.raw(job, id, doorModel, provider.FactoryQuotePath, false); w.Code < 400 || rg.sends.Load() != 2 {
		t.Fatalf("unconfirmed balance released after restart: %d, sends=%d", w.Code, rg.sends.Load())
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
