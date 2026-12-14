package serve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factoryclient "github.com/Agent-Field/codeaf/internal/factory/client"
	"github.com/Agent-Field/codeaf/internal/factory/jobctx"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const retryTestModel = "deepseek/deepseek-v4.1-flash"

func retryRunners(t *testing.T, machine string) (*factoryRig, *httptest.Server, func(string) *factoryclient.WorkerClient) {
	t.Helper()
	const model = retryTestModel
	rg := newFactoryRig(t)
	rg.seam.Edit = factory.LocalSeam(rg.st, rg.now).Edit
	rg.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .01, nil }
	rg.cfg.GitHubClientID, rg.cfg.GitHubHTTPClient = "client", (&fakeGitHub{t: t}).client()
	restartAccessOrg(t, rg.wsOrg)
	memberGitHub(t, map[string]string{"abir": "gh-abir"}, rg.h.workers)
	server := httptest.NewServer(rg.h)
	t.Cleanup(server.Close)
	attach := func(token string) *factoryclient.WorkerClient {
		t.Helper()
		worker := factoryclient.Open(server.URL, token).Worker("")
		if _, err := worker.Attach(t.Context(), api.WorkerAttach{Name: machine, Model: model}); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := worker.PullQuotedRetry(t.Context()); err != nil || ok {
			t.Fatalf("idle pull = %v, %v", ok, err)
		}
		return worker
	}
	return rg, server, attach
}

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
			const model = retryTestModel
			rg, server, attach := retryRunners(t, tc.machine)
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

type retryJob struct {
	*factoryRig
	personal, hosted *factoryclient.WorkerClient
	id               int
	path             string
}

func newRetryJob(t *testing.T, job factory.Item) retryJob {
	t.Helper()
	rg, _, attach := retryRunners(t, "host")
	personal, hosted := attach(rg.tokens["abir"]), attach(testRunnerToken)
	job.Title, job.Repo, job.Assignee, job.WorktreeMachine = "Retry", "acme/api", "abir", "host"
	if job.Stream == nil {
		job.State = factory.StateNew
		job.Failure = &factory.Failure{Step: "write", Code: factory.CodeToolError}
		for _, name := range []string{"plan", "write", "test"} {
			job.Stages = append(job.Stages, factory.Stage{Name: name, Kind: factory.StageChat, On: true})
		}
		job.Stream = &factory.Stream{Cur: 1, Phases: []factory.Phase{
			{Name: "plan", State: factory.PhaseDone, Kind: factory.StageChat},
			{Name: "write", State: factory.PhaseFailed, Kind: factory.StageChat, Failure: job.Failure, Round: 1},
			{Name: "test", State: factory.PhasePending, Kind: factory.StageChat},
		}}
	}
	it, err := rg.st.Create(job)
	if err != nil {
		t.Fatal(err)
	}
	rg.grant(t, api.FactoryModelGrant{Job: it.ID, Repo: it.Repo, StartedBy: "abir", Services: []string{FactoryRunner}, BudgetUSD: it.Cap})
	return retryJob{rg, personal, hosted, it.ID, "/v1/jobs/" + strconv.Itoa(it.ID)}
}

func (j retryJob) approve(t *testing.T, allowance float64, words string, status int) {
	t.Helper()
	_, rev, err := j.st.GetWithRevision(j.id)
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"rev": rev, "model": retryTestModel, "cap_usd": allowance}
	path := j.path + "/retry"
	if words != "" {
		path, body["words"] = j.path+"/proof/send-back", words
	}
	var estimate api.TaskRetryEstimate
	j.do(t, "abir", "POST", path+"/estimate", -1, body, status, &estimate)
	if status == 200 {
		body["quote_id"] = estimate.QuoteID
		j.do(t, "abir", "POST", path, -1, body, 200, nil)
	}
}

func TestRetryLateDirectRecoveryCountsAlongsideUnreportedDoorCall(t *testing.T) {
	req, err := factoryclient.PrepareWorkerReport(api.WorkerReport{}, "old")
	if err != nil {
		t.Fatal(err)
	}
	const old = "lease_old"
	_, digest, err := retainedWorkerReport(api.WorkerRecovery{OriginalLease: old, Body: req.Body, Headers: req.Headers})
	if err != nil {
		t.Fatal(err)
	}
	j := newRetryJob(t, factory.Item{Cap: 2, SpentBefore: 1, ReportReceipts: []factory.WorkerReportReceipt{{Lease: old, Digest: digest, Handle: "abir", Machine: "host"}}})
	j.approve(t, .2, "", 200)
	if _, ok, err := j.hosted.PullQuotedRetry(t.Context()); err != nil || !ok {
		t.Fatalf("pull = %v, %v", ok, err)
	}
	for range 2 {
		if _, err := j.personal.Recover(t.Context(), j.id, old, req, .1); err != nil {
			t.Fatal(err)
		}
	}
	j.cost = .1
	if w := j.runnerCall(j.id, 1000); w.Code != 200 {
		t.Fatalf("remaining allowance: %d %s", w.Code, w.Body)
	}
	if w := j.runnerCall(j.id, 1); w.Code != 402 || j.upstreamCalls() != 1 {
		t.Fatalf("past cap: %d, calls %d", w.Code, j.upstreamCalls())
	}
}

func TestRetryDirectReconcilesHostedSpendAndKeepsBaseline(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1, SpentBefore: .1})
	j.approve(t, .2, "", 200)
	j.cost = .1
	if w := j.runnerCall(j.id, 1000); w.Code != 200 {
		t.Fatal(w.Body)
	}
	j.do(t, "abir", "POST", j.path+"/steps/write/stop", -1, nil, 200, nil)
	if err := j.hosted.Presence(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	j.approve(t, .15, "", 422)
	j.approve(t, .09, "", 200)
	pull, ok, err := j.personal.PullQuotedRetry(t.Context())
	if err != nil || !ok || pull.Job.ModelQuote == nil {
		t.Fatalf("direct pull = %v, %v", ok, err)
	}
	if err := j.personal.Report(t.Context(), pull.Lease.ID, api.WorkerReport{Cost: .03}); err != nil {
		t.Fatal(err)
	}
	j.do(t, "abir", "POST", j.path+"/steps/write/stop", -1, nil, 200, nil)
	j.approve(t, .07, "", 422)
}

func TestRetryStepEditKeepsApprovedRouteAndModel(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1})
	j.approve(t, .2, "", 200)
	j.do(t, "abir", "POST", j.path+"/step-edits", -1, api.StepEditsRequest{Label: map[string]string{"test": "Run tests"}}, 200, nil)
	if _, ok, err := j.personal.PullQuotedRetry(t.Context()); err != nil || ok {
		t.Fatalf("personal pull = %v, %v", ok, err)
	}
	pull, ok, err := j.hosted.PullQuotedRetry(t.Context())
	if err != nil || !ok || pull.Job.Steps[1].RetryModel != retryTestModel {
		t.Fatalf("hosted steps = %+v, %v", pull.Job.Steps, err)
	}
}

func TestRetryOldCallSettlesAgainstRefreshedGrant(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: .01})
	j.gate, j.started = make(chan struct{}), make(chan struct{}, 2)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- j.runnerCall(j.id, 100) }()
	select {
	case <-j.started:
	case w := <-done:
		t.Fatalf("old call: %d %s", w.Code, w.Body)
	case <-time.After(5 * time.Second):
		close(j.gate)
		t.Fatal("provider never started")
	}
	func() {
		defer close(j.gate)
		j.do(t, "abir", "POST", j.path+"/raise_budget", -1, map[string]float64{"budget": 1}, 200, nil)
		j.approve(t, .2, "", 200)
	}()
	if w := <-done; w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := j.runnerCall(j.id, 100); w.Code != 200 {
		t.Fatalf("refreshed grant: %d %s", w.Code, w.Body)
	}
}

func TestRetryStopQueuedSendBackAndApproveOnAnotherRoute(t *testing.T) {
	const words = "Show the tests"
	j := newRetryJob(t, factory.Item{Cap: 1, State: factory.StateLanded, Proof: []factory.Claim{{Text: "original"}}, Stream: &factory.Stream{Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone}}}})
	j.approve(t, .2, words, 200)
	if err := j.hosted.Presence(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	j.do(t, "abir", "POST", j.path+"/steps/prove/stop", -1, nil, 200, nil)
	it, err := j.st.Get(j.id)
	if err != nil || it.State != factory.StateLanded || len(it.Proof) != 1 || it.Proof[0].Text != "original" || !slices.Contains(it.Notes, words) {
		t.Fatalf("cancelled proof = %s, %+v, notes %q, %v", it.State, it.Proof, it.Notes, err)
	}
	j.approve(t, .2, words, 200)
	pull, ok, err := j.personal.PullQuotedRetry(t.Context())
	if err != nil || !ok || pull.Job.ModelQuote == nil || len(pull.Job.Steps) != 2 || pull.Job.Steps[1].Note != words {
		t.Fatalf("new proof = %+v, %v", pull.Job.Steps, err)
	}
}

func TestRetryBringBackClearsDoorLedgerOnlyForJob(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1})
	j.cost = .9
	if w := j.runnerCall(j.id, 9000); w.Code != 200 {
		t.Fatal(w.Body)
	}
	it, err := j.st.Get(j.id)
	if err != nil {
		t.Fatal(err)
	}
	j.do(t, "abir", "POST", j.path+"/drop", -1, nil, 200, nil)
	j.do(t, "abir", "POST", j.path+"/restore", -1, nil, 200, nil)
	if err := j.st.Update(j.id, func(cur *factory.Item) error {
		cur.Stream, cur.Stages, cur.Failure, cur.WorktreeMachine = it.Stream, it.Stages, it.Failure, "host"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	j.approve(t, .2, "", 200)
	j.cost = .2
	if w := j.runnerCall(j.id, 2000); w.Code != 200 {
		t.Fatalf("fresh allowance: %d %s", w.Code, w.Body)
	}
	if total, err := j.st.FactoryJobSpend(j.id); err != nil || total.USD != 1.1 {
		t.Fatalf("ledger = %+v, %v", total, err)
	}
}
