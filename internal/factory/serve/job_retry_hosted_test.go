package serve

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factoryclient "github.com/Agent-Field/codeaf/internal/factory/client"
	"github.com/Agent-Field/codeaf/internal/factory/jobctx"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const retryTestModel = "deepseek/deepseek-v4.1-flash"

type retryJob struct {
	*factoryRig
	worker    *factoryclient.WorkerClient
	id        int
	path, url string
}

func newRetryJob(t *testing.T, job factory.Item, hosted bool) retryJob {
	t.Helper()
	rg := newFactoryRig(t)
	rg.seam.Edit = factory.LocalSeam(rg.st, rg.now).Edit
	rg.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .01, nil }
	rg.cfg.GitHubClientID, rg.cfg.GitHubHTTPClient = "client", (&fakeGitHub{t: t}).client()
	restartAccessOrg(t, rg.wsOrg)
	memberGitHub(t, map[string]string{"abir": "gh-abir"}, rg.h.workers)
	server := httptest.NewServer(rg.h)
	t.Cleanup(server.Close)
	job.Title, job.Repo, job.Assignee, job.WorktreeMachine = "Retry", "acme/api", "abir", "host"
	if job.State == factory.StateLanded {
		job.Proof = []factory.Claim{{Text: "original"}}
		job.Stream = &factory.Stream{Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone}}}
	} else {
		job.State = factory.StateNew
		if job.Failure == nil {
			job.Failure = &factory.Failure{Step: "write", Code: factory.CodeToolError}
		}
		job.Stages = []factory.Stage{{Name: "write", Kind: factory.StageChat, On: true}, {Name: "test", Kind: factory.StageChat, On: true}}
		job.Stream = &factory.Stream{Phases: []factory.Phase{
			{Name: "write", State: factory.PhaseFailed, Kind: factory.StageChat, Failure: job.Failure, Round: 1},
			{Name: "test", State: factory.PhasePending, Kind: factory.StageChat},
		}}
		if job.ModelQuote != nil {
			job.Stream.Phases[0].RetryModel = job.ModelQuote.Model
		}
	}
	it, err := rg.st.Create(job)
	if err != nil {
		t.Fatal(err)
	}
	j := retryJob{factoryRig: rg, id: it.ID, path: "/v1/jobs/" + strconv.Itoa(it.ID), url: server.URL}
	j.worker = j.attach(t, hosted)
	if hosted {
		rg.grant(t, api.FactoryModelGrant{Job: it.ID, Repo: it.Repo, StartedBy: "abir", Services: []string{FactoryRunner}, BudgetUSD: it.Cap})
	}
	return j
}

func (j retryJob) attach(t *testing.T, hosted bool) *factoryclient.WorkerClient {
	t.Helper()
	token := j.tokens["abir"]
	if hosted {
		token = testRunnerToken
	}
	worker := factoryclient.Open(j.url, token).Worker("")
	if _, err := worker.Attach(t.Context(), api.WorkerAttach{Name: "host", Model: retryTestModel}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := worker.PullQuotedRetry(t.Context()); err != nil || ok {
		t.Fatalf("unexpected pull = %v, %v", ok, err)
	}
	return worker
}

func (j retryJob) estimate(t *testing.T, allowance float64, words string) (string, map[string]any) {
	t.Helper()
	var job api.Job
	j.do(t, "abir", "GET", j.path, -1, nil, 200, &job)
	if !slices.Equal(job.RetryModels, []string{retryTestModel}) {
		t.Fatalf("retry models = %v", job.RetryModels)
	}
	body := map[string]any{"rev": job.Version, "model": retryTestModel, "cap_usd": allowance}
	path := j.path + "/retry"
	if words != "" {
		path, body["words"] = j.path+"/proof/send-back", words
	}
	var q api.TaskRetryEstimate
	j.do(t, "abir", "POST", path+"/estimate", -1, body, 200, &q)
	body["quote_id"] = q.QuoteID
	return path, body
}

func (j retryJob) approve(t *testing.T, allowance float64, words string) string {
	t.Helper()
	path, body := j.estimate(t, allowance, words)
	j.do(t, "abir", "POST", path, -1, body, 200, nil)
	return body["quote_id"].(string)
}

func (j retryJob) pull(t *testing.T) api.WorkerPull {
	t.Helper()
	pull, ok, err := j.worker.PullQuotedRetry(t.Context())
	if err != nil || !ok || pull.Lease.Job != j.id {
		t.Fatalf("pull = %v, %v", ok, err)
	}
	return pull
}

func TestRetryRefusesAmbiguousOrChangedRoute(t *testing.T) {
	for _, tc := range []struct {
		name, words      string
		hosted, approved bool
	}{
		{"mixed", "different ways", true, false},
		{"changed estimate", "current estimate", true, false},
		{"direct to hosted", "previous", false, true},
		{"hosted to direct", "previous", true, true},
		{"outstanding hosted call", "previous", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := newRetryJob(t, factory.Item{Cap: 1}, tc.hosted)
			if tc.approved {
				j.approve(t, .2, "")
				j.do(t, "abir", "POST", j.path+"/steps/write/stop", -1, nil, 200, nil)
			}
			path, body := j.estimate(t, .1, "")
			if tc.name != "mixed" {
				if err := j.worker.Presence(t.Context(), true); err != nil {
					t.Fatal(err)
				}
			}
			j.attach(t, !tc.hosted)
			refuse := func(url string) {
				t.Helper()
				if w := j.send(j.tokens["abir"], "POST", url, body); w.Code != 409 || !strings.Contains(w.Body.String(), tc.words) {
					t.Errorf("%s = %d %s, want 409 containing %q", url, w.Code, w.Body, tc.words)
				}
			}
			switch tc.name {
			case "changed estimate":
				refuse(path)
			case "outstanding hosted call":
				j.duringCall(t, 9000, func() { refuse(path + "/estimate"); refuse(path) })
			default:
				refuse(path + "/estimate")
				refuse(path)
			}
		})
	}
}

func (j retryJob) checkCall(t *testing.T, tokens, status int) {
	t.Helper()
	if w := j.runnerCall(j.id, tokens); w.Code != status {
		t.Fatalf("call for %d tokens = %d %s, want %d", tokens, w.Code, w.Body, status)
	}
}

func TestJobRetryAndProofUseTheRunnersBudget(t *testing.T) {
	for _, tc := range []struct {
		name, words string
		hosted      bool
		cap         float64
	}{
		{"legacy hosted quote", "", true, .21}, {"hosted", "", true, 3}, {"hosted capped grant", "", true, .015},
		{"hosted organization limit", "", true, .015}, {"hosted proof", "Show the tests", true, 3},
		{"local OpenRouter", "", false, 3}, {"no GitHub access", "", false, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := factory.Item{Cap: tc.cap, SpentBefore: .01}
			if tc.words != "" {
				job.State = factory.StateLanded
			}
			if tc.name == "legacy hosted quote" {
				job.ModelQuote = &factory.JobModelQuote{ID: "old", Model: retryTestModel, BeforeUSD: .01, USD: .2}
				job.Failure = &factory.Failure{Step: "write", Code: factory.CodeToolError, Detail: provider.ErrQuoteUnsupported.Error()}
				job.ReportReceipts = []factory.WorkerReportReceipt{{Machine: "host", Handle: factory.ServerRunnerHandle}}
			}
			j := newRetryJob(t, job, tc.hosted)
			if tc.name == "no GitHub access" {
				memberGitHub(t, nil, j.h.workers)
				j.attach(t, true)
			}
			if job.Cap == .015 {
				j.checkCall(t, 151, 402)
				j.do(t, "abir", "POST", j.path+"/raise_budget", -1, map[string]float64{"budget": 3}, 200, nil)
			}
			estimate := j.approve(t, .01, tc.words)
			if tc.name == "hosted" || tc.name == "local OpenRouter" {
				j.attach(t, !tc.hosted)
			}
			got, err := j.st.Get(j.id)
			if err != nil || got.State != factory.StateQueued || got.Stream.Phases[got.Stream.Cur].RetryModel != retryTestModel {
				t.Fatalf("queued job = %+v, %v", got, err)
			}
			pull := j.pull(t)
			if !tc.hosted {
				if q := got.ModelQuote; q == nil || q.ID != estimate || q.Model != retryTestModel || q.USD != .01 || q.BeforeUSD != .01 {
					t.Fatalf("direct OpenRouter quote = %+v", q)
				}
				return
			}
			if got.Cap != .02 || !got.CapChosen || got.ModelQuote != nil {
				t.Errorf("cap = %g, chosen = %t, quote = %+v", got.Cap, got.CapChosen, got.ModelQuote)
			}
			if tc.name == "hosted organization limit" {
				j.setAccessPolicy(t, func(p *acl.Policy) { p.Factory.MonthlyCapUSD = .005 })
				if w := j.runnerCall(j.id, 100); w.Code != 402 || j.upstreamCalls() != 0 || !strings.Contains(w.Body.String(), "organization") {
					t.Fatalf("organization cap = %d %s", w.Code, w.Body)
				}
				return
			}
			step := api.ToItem(pull.Job)
			client, err := provider.NewClient(provider.Config{BaseURL: j.url + api.FactoryModelPath, APIKey: testRunnerToken, Model: step.Stream.Phases[step.Stream.Cur].RetryModel})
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
			if w := j.runnerCall(j.id, 1); w.Code != 402 || j.upstreamCalls() != 1 {
				t.Errorf("past cap = %d, upstream calls = %d", w.Code, j.upstreamCalls())
			}
		})
	}
}

func TestRetryStepEditKeepsApprovedRouteAndModel(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1}, true)
	j.approve(t, .2, "")
	j.do(t, "abir", "POST", j.path+"/step-edits", -1, api.StepEditsRequest{Label: map[string]string{"test": "Run tests"}}, 200, nil)
	j.attach(t, false)
	if steps := j.pull(t).Job.Steps; steps[0].RetryModel != retryTestModel {
		t.Fatalf("hosted steps = %+v", steps)
	}
}

func (j retryJob) duringCall(t *testing.T, tokens int, change func()) {
	t.Helper()
	j.gate, j.started = make(chan struct{}), make(chan struct{}, 2)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- j.runnerCall(j.id, tokens) }()
	select {
	case <-j.started:
	case w := <-done:
		t.Fatalf("old call: %d %s", w.Code, w.Body)
	case <-time.After(5 * time.Second):
		close(j.gate)
		t.Fatal("provider never started")
	}
	func() { defer close(j.gate); change() }()
	if w := <-done; w.Code != 200 {
		t.Fatal(w.Body)
	}
}

func TestRetryApprovalWaitsForOutstandingCall(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1}, true)
	j.cost = .3
	path, body := j.estimate(t, .1, "")
	j.duringCall(t, 3000, func() {
		if w := j.send(j.tokens["abir"], "POST", path, body); w.Code != 409 || !strings.Contains(w.Body.String(), "model call") {
			t.Errorf("approval while spending = %d %s", w.Code, w.Body)
		}
	})
	j.do(t, "abir", "POST", path, -1, body, 200, nil)
	if it, err := j.st.Get(j.id); err != nil || it.Cap != .4 {
		t.Fatalf("cap after settlement = %g, %v", it.Cap, err)
	}
	j.reopenGrant(t)
	j.cost = .01
	j.checkCall(t, 100, 200)
}

func TestRetryStaleRefusalCannotCapRefreshedGrant(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: .01}, true)
	_, old, _ := j.h.config.FactoryMeter.state.attribution(FactoryRunner, j.id, j.now)
	limit, release, err := j.h.factoryHold(old, .02)
	if err != nil || release != nil {
		t.Fatalf("old refusal: %v", err)
	}
	j.do(t, "abir", "POST", j.path+"/raise_budget", -1, map[string]float64{"budget": 1}, 200, nil)
	j.approve(t, .2, "")
	j.reopenGrant(t)
	j.h.factoryCapped(old, limit, .02)
	j.checkCall(t, 100, 200)
}

func TestRetryStopUnleasedSendBack(t *testing.T) {
	for _, started := range []bool{false, true} {
		const words = "Show the tests"
		j := newRetryJob(t, factory.Item{Cap: 1, State: factory.StateLanded}, true)
		j.approve(t, .2, words)
		if started {
			pull := j.pull(t)
			if err := j.worker.Report(t.Context(), pull.Lease.ID, api.WorkerReport{
				Cost: .05, Steps: []api.StepReport{{Name: "prove", State: api.StepRunning, Round: 1}},
				Claims: []api.Claim{{Text: "original", Proven: true, Evidence: &api.Evidence{Kind: "test", Ref: "replaced"}},
					{Text: "extra"}, {Text: "rule", Evidence: &api.Evidence{Kind: "policy", Ref: "new"}}},
			}); err != nil {
				t.Fatal(err)
			}
			if err := j.worker.HandBack(t.Context(), pull.Lease.ID); err != nil {
				t.Fatal(err)
			}
		}
		j.do(t, "abir", "POST", j.path+"/steps/prove/stop", -1, nil, 200, nil)
		it, err := j.st.Get(j.id)
		if err != nil || it.State != factory.StateLanded || len(it.Proof) != 1 || it.Proof[0].Text != "original" || it.Proof[0].Evidence != "" || len(it.Policy) != 0 || !slices.Contains(it.Notes, words) {
			t.Fatalf("cancelled proof = %s, %+v, notes %q, %v", it.State, it.Proof, it.Notes, err)
		}
		if started && (factory.JobLifetimeSpent(it) != .05 || it.Stream.Phases[1].Round != 1) {
			t.Fatal("lost the interrupted proof's cost or round")
		}
		j.approve(t, .1, words)
		if steps := j.pull(t).Job.Steps; steps[len(steps)-1].Note != words {
			t.Fatalf("new proof = %+v", steps)
		}
	}
}

func TestRetryBringBackClearsDoorLedgerOnlyForJob(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1}, true)
	it, err := j.st.Get(j.id)
	if err != nil {
		t.Fatal(err)
	}
	j.cost = .05
	j.checkCall(t, 4000, 200)
	j.cost = .85
	j.duringCall(t, 8500, func() {
		j.do(t, "abir", "POST", j.path+"/drop", -1, nil, 200, nil)
		j.do(t, "abir", "POST", j.path+"/restore", -1, nil, 200, nil)
	})
	if err := j.st.Update(j.id, func(cur *factory.Item) error {
		cur.Stream, cur.Stages, cur.Failure, cur.WorktreeMachine = it.Stream, it.Stages, it.Failure, "host"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	j.approve(t, .2, "")
	if fresh, err := j.st.Get(j.id); err != nil || fresh.Cap != .2 {
		t.Fatalf("fresh cap = %g, %v", fresh.Cap, err)
	}
	j.reopenGrant(t)
	j.cost = .2
	j.checkCall(t, 2000, 200)
	if total, err := j.st.FactoryJobSpend(j.id); err != nil || total.USD != 1.1 {
		t.Fatalf("ledger = %+v, %v", total, err)
	}
}

func (j retryJob) reopenGrant(t *testing.T) {
	t.Helper()
	if w := j.send(testRunnerToken, "GET", api.FactoryModelAccessPath+"/"+strconv.Itoa(j.id), nil); w.Code != 404 {
		t.Fatalf("runner found stale grant: %d %s", w.Code, w.Body)
	}
	it, err := j.st.Get(j.id)
	if err != nil {
		t.Fatal(err)
	}
	j.grant(t, api.FactoryModelGrant{Job: j.id, Repo: it.Repo, StartedBy: "abir", Services: []string{FactoryRunner}, BudgetUSD: it.Cap})
}

func TestRetryReplacesExpiredGrant(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1}, true)
	st := j.h.config.FactoryMeter.state
	st.mu.Lock()
	st.grants[j.id].expires = j.now
	st.mu.Unlock()
	j.checkCall(t, 100, 403)
	j.approve(t, .1, "")
	j.reopenGrant(t)
	j.checkCall(t, 100, 200)
}

func TestSendBackRechecksRaisedRepoCap(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1, State: factory.StateLanded}, true)
	setCap := func(cap float64) {
		j.setAccessPolicy(t, func(p *acl.Policy) { p.Factory.RepoMonthlyCapUSD = map[string]float64{"acme/api": cap} })
	}
	setCap(.005)
	j.checkCall(t, 100, 402)
	setCap(.02)
	j.approve(t, .1, "Show the tests")
	j.reopenGrant(t)
	j.checkCall(t, 100, 200)
	j.checkCall(t, 101, 402)
}

func TestBringBackReopensExhaustedGrant(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: .01}, true)
	j.checkCall(t, 100, 200)
	j.checkCall(t, 1, 402)
	j.do(t, "abir", "POST", j.path+"/drop", -1, nil, 200, nil)
	j.do(t, "abir", "POST", j.path+"/restore", -1, nil, 200, nil)
	j.reopenGrant(t)
	j.checkCall(t, 100, 200)
}

func TestRetryRouteSurvivesCompletedStep(t *testing.T) {
	for _, hosted := range []bool{true, false} {
		j := newRetryJob(t, factory.Item{Cap: 1}, hosted)
		j.approve(t, .2, "")
		pull := j.pull(t)
		other := j.attach(t, !hosted)
		if err := j.worker.Report(t.Context(), pull.Lease.ID, api.WorkerReport{Steps: []api.StepReport{
			{Name: "write", State: api.StepDone, Round: 2}, {Name: "test", State: api.StepRunning, Round: 1},
		}}); err != nil {
			t.Fatal(err)
		}
		if err := j.worker.HandBack(t.Context(), pull.Lease.ID); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := other.PullQuotedRetry(t.Context()); err != nil || ok {
			t.Fatalf("opposite route after hosted=%t: leased=%t, err=%v", hosted, ok, err)
		}
		j.pull(t)
	}
}

func (j retryJob) conflictingRunner(t *testing.T) {
	t.Helper()
	other := factoryclient.Open(j.url, testRunnerToken).Worker("")
	if _, err := other.Attach(t.Context(), api.WorkerAttach{Name: "host", Model: "test/other"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := other.PullQuotedRetry(t.Context()); err != nil || ok {
		t.Fatalf("unexpected pull: %t, %v", ok, err)
	}
}

func TestRetryConflictingPinAfterApproval(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1}, true)
	j.approve(t, .1, "")
	j.conflictingRunner(t)
}

func TestRetryRefusesConflictingMachinePins(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1}, true)
	path, body := j.estimate(t, .1, "")
	j.conflictingRunner(t)
	var job api.Job
	j.do(t, "abir", "GET", j.path, -1, nil, 200, &job)
	if job.RetryModels == nil || len(job.RetryModels) != 0 {
		t.Errorf("retry models = %#v, want []", job.RetryModels)
	}
	for _, url := range []string{path + "/estimate", path} {
		if w := j.send(j.tokens["abir"], "POST", url, body); w.Code != 409 || !strings.Contains(w.Body.String(), "different models") {
			t.Errorf("%s = %d %s", url, w.Code, w.Body)
		}
	}
}

func TestRetryCachedGrant(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1}, true)
	old := j.grant(t, api.FactoryModelGrant{Job: j.id, Repo: "acme/api", Services: []string{"swe-af"}, BudgetUSD: 1})
	j.checkCall(t, 100, 200)
	j.approve(t, .01, "")
	j.pull(t)
	if w := j.call(old.Token, 1); w.Code != 401 {
		t.Fatalf("old node access = %d %s", w.Code, w.Body)
	}
	// Older runners skip registration for ten minutes after opening access.
	j.checkCall(t, 100, 200)
	j.checkCall(t, 1, 402)
}

func TestRetryFirstApprovalCountsJobOnlyAndDoorCharges(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1, SpentBefore: .6}, true)
	path, body := j.estimate(t, .4, "")
	j.cost = .3
	j.checkCall(t, 3000, 200)
	for _, url := range []string{path + "/estimate", path} {
		if w := j.send(j.tokens["abir"], "POST", url, body); w.Code != 422 || !strings.Contains(w.Body.String(), "remaining") {
			t.Fatalf("%s after $0.90 spent = %d %s", url, w.Code, w.Body)
		}
	}
	j.approve(t, .1, "")
	j.reopenGrant(t)
	j.cost = .1
	j.checkCall(t, 1000, 200)
	j.checkCall(t, 1, 402)
}

func TestRetryRaiseBudgetRestoresAccess(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1}, true)
	j.approve(t, 1, "")
	j.reopenGrant(t)
	pull := j.pull(t)
	j.cost = 1
	j.checkCall(t, 10000, 200)
	j.checkCall(t, 1, 402)
	if err := j.worker.Report(t.Context(), pull.Lease.ID, api.WorkerReport{Cost: 1, Question: &api.Question{Kind: "cap", Text: "Raise the budget?"}}); err != nil {
		t.Fatal(err)
	}
	j.do(t, "abir", "POST", j.path+"/raise_budget", -1, map[string]float64{"budget": 2}, 200, nil)
	j.checkCall(t, 10000, 200)
	j.checkCall(t, 1, 402)
}

func TestRetryReplacementRunnerMustAllowApprovedModel(t *testing.T) {
	for _, state := range []factory.State{factory.StateNew, factory.StateLanded} {
		j := newRetryJob(t, factory.Item{Cap: 1, State: state}, true)
		words := ""
		if state == factory.StateLanded {
			words = "Show the tests"
		}
		j.approve(t, .1, words)
		j.now = j.now.Add(j.h.runnerOfflineAfter() + time.Second)
		j.conflictingRunner(t)
	}
}

func TestBringBackSharedServiceSpendsOnlyCurrentRun(t *testing.T) {
	j := newRetryJob(t, factory.Item{Cap: 1}, true)
	g := api.FactoryModelGrant{Job: j.id, Repo: "acme/api", Services: []string{"swe-af"}, BudgetUSD: 1}
	j.grant(t, g)
	j.cost = 1
	if w := j.call(testSweafToken, 10000); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if err := j.st.Update(j.id, func(it *factory.Item) error {
		it.NodeSpent = 1
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	j.do(t, "abir", "POST", j.path+"/drop", -1, nil, 200, nil)
	j.do(t, "abir", "POST", j.path+"/restore", -1, nil, 200, nil)
	access := j.grant(t, g)
	g.Job++
	j.grant(t, g)
	j.cost = .2
	if w := j.call(access.Token, 2000); w.Code != 200 {
		t.Fatal(w.Body)
	}
	w := j.send(testRunnerToken, "GET", api.FactoryModelAccessPath+"/"+strconv.Itoa(j.id), nil)
	var state api.FactoryModelGrantState
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || state.NodeSpentUSD != .2 || state.SpentUSD != .2 {
		t.Errorf("grant state = %s, %v", w.Body, err)
	}
	if w := j.call(testSweafToken, 8000); w.Code != 200 {
		t.Errorf("shared call = %d %s", w.Code, w.Body)
	}
	if w := j.call(testSweafToken, 8001); w.Code != 402 {
		t.Errorf("shared over budget = %d %s", w.Code, w.Body)
	}
}
