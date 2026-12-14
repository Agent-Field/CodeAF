package serve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factoryclient "github.com/Agent-Field/codeaf/internal/factory/client"
	"github.com/Agent-Field/codeaf/internal/factory/jobctx"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func TestJobRetryAndProofUseTheRunnersBudget(t *testing.T) {
	for _, tc := range []struct {
		name, action, machine string
		capped                bool
	}{
		{"hosted", "retry", "host", false},
		{"hosted capped grant", "retry", "host", true},
		{"hosted organization limit", "retry", "host", true},
		{"hosted prior direct spend", "retry", "host", false},
		{"hosted proof", "proof/send-back", "host", false},
		{"local OpenRouter", "retry", "laptop", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const model = "deepseek/deepseek-v4.1-flash"
			rg := newFactoryRig(t)
			rg.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .01, nil }
			rg.cfg.GitHubClientID, rg.cfg.GitHubHTTPClient = "client", (&fakeGitHub{t: t}).client()
			restartAccessOrg(t, rg.wsOrg)
			memberGitHub(t, map[string]string{"abir": "gh-abir"}, rg.h.workers)
			server := httptest.NewServer(rg.h)
			defer server.Close()
			attach := func(token string) *factoryclient.WorkerClient {
				t.Helper()
				worker := factoryclient.Open(server.URL, token).Worker("")
				if _, err := worker.Attach(t.Context(), api.WorkerAttach{Name: tc.machine, Model: model}); err != nil {
					t.Fatal(err)
				}
				if _, ok, err := worker.PullQuotedRetry(t.Context()); err != nil || ok {
					t.Fatalf("idle pull = %v, %v", ok, err)
				}
				return worker
			}
			personal := attach(rg.tokens["abir"])
			var worker *factoryclient.WorkerClient
			if tc.machine == "host" {
				worker = attach(testRunnerToken)
			}
			failure := &factory.Failure{Step: "write", Code: factory.CodeToolError}
			job := factory.Item{Title: "Retry", Repo: "acme/api", Assignee: "abir", WorktreeMachine: tc.machine, Cap: 3,
				ModelQuote: &factory.JobModelQuote{ID: "previous", Model: model, USD: .5},
				State:      factory.StateNew, Failure: failure, Stages: []factory.Stage{{Name: "write", Kind: factory.StageChat, On: true}},
				Stream: &factory.Stream{Spent: .01, Phases: []factory.Phase{{Name: "write", Kind: factory.StageChat, State: factory.PhaseFailed, Failure: failure}}}}
			body := map[string]any{"model": model, "cap_usd": .01}
			if tc.action == "proof/send-back" {
				job.State, job.Failure = factory.StateLanded, nil
				job.Stream.Phases[0] = factory.Phase{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone}
				body["words"] = "Show the tests"
			}
			if tc.capped {
				job.Cap = .015
			}
			it, err := rg.st.Create(job)
			if err != nil {
				t.Fatal(err)
			}
			path := "/v1/jobs/" + strconv.Itoa(it.ID)
			if tc.machine == "host" {
				// Only the job records the earlier direct spend. Its door ledger starts empty.
				rg.grant(t, api.FactoryModelGrant{Job: it.ID, Repo: it.Repo, StartedBy: "abir", Services: []string{FactoryRunner}, BudgetUSD: it.Cap})
			}
			if tc.capped {
				if w := rg.runnerCall(it.ID, 151); w.Code != http.StatusPaymentRequired {
					t.Fatalf("old cap = %d %s", w.Code, w.Body)
				}
				rg.do(t, "abir", "POST", path+"/raise_budget", -1, map[string]float64{"budget": 3}, 200, nil)
			}
			var detail struct {
				Version     int      `json:"version"`
				RetryModels []string `json:"retry_models"`
			}
			rg.do(t, "abir", "GET", path, -1, nil, 200, &detail)
			if !slices.Equal(detail.RetryModels, []string{model}) {
				t.Errorf("retry models = %v", detail.RetryModels)
			}
			body["rev"] = detail.Version
			var estimate api.TaskRetryEstimate
			rg.do(t, "abir", "POST", path+"/"+tc.action+"/estimate", -1, body, 200, &estimate)
			body["quote_id"] = estimate.QuoteID
			rg.do(t, "abir", "POST", path+"/"+tc.action, -1, body, 200, nil)
			got, err := rg.st.Get(it.ID)
			if err != nil || got.State != factory.StateQueued || got.Stream.Phases[got.Stream.Cur].RetryModel != model {
				t.Fatalf("queued job = %+v, %v", got, err)
			}
			if tc.machine == "laptop" {
				if q := got.ModelQuote; q == nil || q.ID != estimate.QuoteID || q.Model != model || q.USD != .01 || q.BeforeUSD != .01 {
					t.Fatalf("direct OpenRouter quote = %+v", q)
				}
				// A server runner returning after approval cannot take the direct retry.
				attach(testRunnerToken)
				if pull, ok, err := personal.PullQuotedRetry(t.Context()); err != nil || !ok || pull.Lease.Job != it.ID {
					t.Fatalf("personal pull = %v, %v", ok, err)
				}
				return
			}
			if tc.name == "hosted" {
				if _, ok, err := personal.PullQuotedRetry(t.Context()); err != nil || ok {
					t.Fatalf("personal runner took hosted retry = %v, %v", ok, err)
				}
			}
			if got.Cap != .02 || !got.CapChosen || got.ModelQuote != nil {
				t.Errorf("cap = %g, chosen = %t, quote = %+v", got.Cap, got.CapChosen, got.ModelQuote)
			}
			pull, ok, err := worker.PullQuotedRetry(t.Context())
			if err != nil || !ok || pull.Lease.Job != it.ID {
				t.Fatalf("pull = %v, %v", ok, err)
			}
			switch tc.name {
			case "hosted prior direct spend":
				if w := rg.runnerCall(it.ID, 150); w.Code != http.StatusPaymentRequired || rg.upstreamCalls() != 0 {
					t.Fatalf("call larger than the allowance = %d, upstream calls = %d", w.Code, rg.upstreamCalls())
				}
				return
			case "hosted organization limit":
				policy, err := rg.st.OrgPolicy()
				if err != nil {
					t.Fatal(err)
				}
				policy.Factory.MonthlyCapUSD = .005
				if _, err := rg.st.SavePolicy(policy, policy.Rev); err != nil {
					t.Fatal(err)
				}
				if w := rg.runnerCall(it.ID, 100); w.Code != http.StatusPaymentRequired || rg.upstreamCalls() != 0 || !strings.Contains(w.Body.String(), "organization") {
					t.Fatalf("organization cap = %d %s, upstream calls = %d", w.Code, w.Body, rg.upstreamCalls())
				}
				return
			}
			step := api.ToItem(pull.Job)
			client, err := provider.NewClient(provider.Config{BaseURL: server.URL + api.FactoryModelPath, APIKey: testRunnerToken, Model: step.Stream.Phases[step.Stream.Cur].RetryModel})
			if err != nil {
				t.Fatal(err)
			}
			ctx := jobctx.With(t.Context(), step.ID)
			if q := step.ModelQuote; q != nil {
				ctx = provider.WithQuoteBudget(ctx, &provider.QuoteBudget{ID: q.ID, Model: q.Model, USD: q.USD})
			}
			messages := []ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "Hi"}}}}
			if _, err := client.CompleteWithMessages(ctx, messages, ai.WithMaxTokens(100)); err != nil {
				t.Errorf("retry model call: %v", err)
			}
			if w := rg.runnerCall(it.ID, 1); w.Code != http.StatusPaymentRequired || rg.upstreamCalls() != 1 {
				t.Errorf("past cap = %d, upstream calls = %d", w.Code, rg.upstreamCalls())
			}
		})
	}
}
