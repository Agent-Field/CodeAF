package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func newHostedRetryOrg(t *testing.T, price float64, sendBack func(int, string) error) *wsOrg {
	t.Helper()
	o := newServerRunnerOrg(t)
	id, client := o.h.config.GitHubClientID, o.h.config.GitHubHTTPClient
	if sendBack != nil {
		o.seam.SendBack = sendBack
	}
	o.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return price, nil }
	restartAccessOrg(t, o)
	o.h.config.GitHubClientID, o.h.config.GitHubHTTPClient = id, client
	memberGitHub(t, map[string]string{"abir": "gh-abir", "santosh": "gh-santosh"}, o.h.workers)
	return o
}

func attachOrgRunner(t *testing.T, o *wsOrg, slot int) api.WorkerAttached {
	t.Helper()
	var got api.WorkerAttached
	o.request(t, "POST", "/v1/workers/attach", testRunnerToken, api.WorkerAttach{
		Name: "org runner", Machine: "org-runner", Model: "org/one-model", Slots: 2, Slot: slot,
	}, 201, &got)
	return got
}

func createFailedChatJob(t *testing.T, o *wsOrg, capUSD, spentBefore float64, machine string) factory.Item {
	t.Helper()
	failure := &factory.Failure{Step: "write", Code: factory.CodeToolError, Detail: "provider failed"}
	it, err := o.st.Create(factory.Item{
		Repo: "acme/api", Title: "Fix parser", State: factory.StateNew, Assignee: "abir",
		Cap: capUSD, SpentBefore: spentBefore, WorktreeMachine: machine, Failure: failure,
		Stages: []factory.Stage{{Name: "plan", Kind: factory.StageChat, On: true}, {Name: "write", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Cur: 1, Phases: []factory.Phase{
			{Name: "plan", Kind: factory.StageChat, State: factory.PhaseDone, Round: 1},
			{Name: "write", Kind: factory.StageChat, State: factory.PhaseFailed, Failure: failure, Round: 1},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func readJob(t *testing.T, o *wsOrg, id int) api.Job {
	t.Helper()
	var body struct{ api.Job }
	o.do(t, "abir", "GET", fmt.Sprintf("/v1/jobs/%d", id), -1, nil, 200, &body)
	return body.Job
}

func pullWorker(t *testing.T, o *wsOrg, cred string, status int, out *api.WorkerPull) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/v1/workers/pull", nil)
	r.RemoteAddr = "192.0.2.9:1234"
	r.Header.Set("Authorization", "Bearer "+cred)
	r.Header.Set(api.QuotedRetryHeader, "1")
	r.Header.Set(api.WorkerModelQuoteHeader, "1")
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("GET /v1/workers/pull = %d %s; want %d", w.Code, w.Body, status)
	}
	if out != nil && status == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

func approveRetry(t *testing.T, o *wsOrg, id, rev int, model string, capUSD float64) api.TaskRetryEstimate {
	t.Helper()
	var est api.TaskRetryEstimate
	o.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/retry/estimate", id), -1,
		api.JobRetry{Rev: &rev, Model: model, CapUSD: capUSD}, 200, &est)
	o.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/retry", id), -1,
		api.JobRetry{Rev: &rev, Model: model, CapUSD: capUSD, QuoteID: est.QuoteID}, 200, nil)
	return est
}

func TestHostedTryAgainRequeuesWithoutQuoteAndKeepsCap(t *testing.T) {
	o := newHostedRetryOrg(t, 0.05, nil)
	server := attachOrgRunner(t, o, 1)
	it := createFailedChatJob(t, o, 2.0, 0.50, "org-runner")

	view := readJob(t, o, it.ID)
	if len(view.RetryModels) != 1 || view.RetryModels[0] != "org/one-model" || view.Can.ProofSendBack {
		t.Fatalf("RetryModels=%v ProofSendBack=%v; want [org/one-model], false", view.RetryModels, view.Can.ProofSendBack)
	}
	// Even an unchanged desktop sending another model gets priced and queued on the runner's one model.
	est := approveRetry(t, o, it.ID, view.Version, "other/model", 0.25)
	if est.Model != "org/one-model" || est.CapUSD != 1.50 || est.QuoteID == "" {
		t.Fatalf("estimate = model=%q cap=%g quote=%q; want org/one-model, 1.5, non-empty", est.Model, est.CapUSD, est.QuoteID)
	}
	saved, err := o.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.State != factory.StateQueued || saved.ModelQuote != nil || saved.Cap != 2.0 ||
		saved.Stages[1].Model != "org/one-model" || saved.Stream.Phases[1].RetryModel != "" ||
		saved.Stream.Phases[1].State != factory.PhasePending {
		t.Fatalf("saved state=%s quote=%v cap=%g stageModel=%q retryModel=%q phase=%s",
			saved.State, saved.ModelQuote, saved.Cap, saved.Stages[1].Model, saved.Stream.Phases[1].RetryModel, saved.Stream.Phases[1].State)
	}
	var pulled api.WorkerPull
	pullWorker(t, o, server.Credential, 200, &pulled)
	if pulled.Lease.Job != it.ID || pulled.Job.ModelQuote != nil || pulled.Job.Steps[1].RetryModel != "" {
		t.Fatalf("pulled job=%d quote=%v retryModel=%q", pulled.Lease.Job, pulled.Job.ModelQuote, pulled.Job.Steps[1].RetryModel)
	}
}

func TestHostedTryAgainRefusesWhenBudgetExhaustedAndResumesAfterRaise(t *testing.T) {
	o := newHostedRetryOrg(t, 0.05, nil)
	attachOrgRunner(t, o, 1)

	// Meter ledger view ($1.00) overrides stale job books ($0.20).
	byMeter := createFailedChatJob(t, o, 1.0, 0.20, "org-runner")
	if err := o.st.AddFactoryCall(store.FactoryCall{
		At: o.h.clock().UTC().Format("2006-01-02T15:04:05Z"), Job: byMeter.ID, Repo: "acme/api",
		Model: "org/one-model", StartedBy: "abir", Service: FactoryRunner, CostUSD: 1.0, Key: "meter-1",
	}); err != nil {
		t.Fatal(err)
	}
	before := readJob(t, o, byMeter.ID)
	rev := before.Version
	msg := o.request(t, "POST", fmt.Sprintf("/v1/jobs/%d/retry/estimate", byMeter.ID), o.tokens["abir"],
		api.JobRetry{Rev: &rev, Model: "org/one-model", CapUSD: 0.25}, 422, nil)
	if !strings.Contains(msg, "no budget left") || !strings.Contains(msg, "Raise the job's budget") {
		t.Fatalf("no-budget refusal = %q", msg)
	}
	if after := readJob(t, o, byMeter.ID); after.Version != before.Version || after.State != before.State {
		t.Fatalf("refusal mutated job: rev %d->%d state %s->%s", before.Version, after.Version, before.State, after.State)
	}

	// Remaining ($0.02) below one step estimate ($0.05) uses the larger figure (job books) and refuses.
	tooSmall := createFailedChatJob(t, o, 1.0, 0.98, "org-runner")
	small := readJob(t, o, tooSmall.ID)
	srev := small.Version
	msg = o.request(t, "POST", fmt.Sprintf("/v1/jobs/%d/retry/estimate", tooSmall.ID), o.tokens["abir"],
		api.JobRetry{Rev: &srev, Model: "org/one-model", CapUSD: 0.25}, 422, nil)
	if !strings.Contains(msg, "not have enough budget left") || !strings.Contains(msg, "Raise the job's budget") ||
		readJob(t, o, tooSmall.ID).Version != small.Version {
		t.Fatalf("small-remaining refusal = %q", msg)
	}

	// Raising the budget reopens a capped live grant and allows Try again.
	o.request(t, "POST", api.FactoryModelAccessPath, testRunnerToken, api.FactoryModelGrant{
		Job: byMeter.ID, Repo: "acme/api", StartedBy: "abir", BudgetUSD: 1.0, Services: []string{FactoryRunner},
	}, 200, nil)
	o.h.factoryCapped([]api.FactoryModelGrant{{Job: byMeter.ID}}, factoryLimit{kind: api.FactoryLimitJob, words: "capped"}, 0)
	o.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/raise_budget", byMeter.ID), -1, map[string]any{"budget": 2.0}, 200, nil)
	if est := approveRetry(t, o, byMeter.ID, readJob(t, o, byMeter.ID).Version, "org/one-model", 0.25); est.CapUSD != 1.0 {
		t.Fatalf("remaining after raise = %g; want 1.0", est.CapUSD)
	}
	var state api.FactoryModelGrantState
	o.request(t, "GET", fmt.Sprintf("%s/%d", api.FactoryModelAccessPath, byMeter.ID), testRunnerToken, nil, 200, &state)
	if state.State != api.FactoryGrantOpen || state.BudgetUSD != 2.0 {
		t.Fatalf("grant after raise+retry = state=%q budget=%g; want open, 2.0", state.State, state.BudgetUSD)
	}
}

func TestDirectRunnerKeepsQuotedRetryAndAmbiguousRouteRefuses(t *testing.T) {
	o := newHostedRetryOrg(t, 0.05, nil)
	server := attachOrgRunner(t, o, 1)
	var direct api.WorkerAttached
	o.request(t, "POST", "/v1/workers/attach", o.tokens["abir"], api.WorkerAttach{
		Name: "abir mac", Machine: "abir-mac", Handle: "abir", Slots: 2,
	}, 201, &direct)

	ambig := createFailedChatJob(t, o, 2.0, 0, "")
	av := readJob(t, o, ambig.ID)
	arev := av.Version
	msg := o.request(t, "POST", fmt.Sprintf("/v1/jobs/%d/retry/estimate", ambig.ID), o.tokens["abir"],
		api.JobRetry{Rev: &arev, Model: "test/retry", CapUSD: 0.2}, 409, nil)
	if !strings.Contains(msg, "Both an organization runner and a personal runner") || readJob(t, o, ambig.ID).Version != av.Version {
		t.Fatalf("ambiguous refusal = %q", msg)
	}

	job := createFailedChatJob(t, o, 4.0, 0, "abir-mac")
	view := readJob(t, o, job.ID)
	if view.RetryModels != nil {
		t.Fatalf("direct RetryModels = %v; want nil", view.RetryModels)
	}
	est := approveRetry(t, o, job.ID, view.Version, "test/retry", 0.2)
	saved, _ := o.st.Get(job.ID)
	if saved.ModelQuote == nil || saved.ModelQuote.ID != est.QuoteID || saved.ModelQuote.Model != "test/retry" ||
		saved.ModelQuote.USD != 0.2 || saved.Cap != 0.2 || saved.Stream.Phases[1].RetryModel != "test/retry" {
		t.Fatalf("direct retry quote=%+v cap=%g retryModel=%q", saved.ModelQuote, saved.Cap, saved.Stream.Phases[1].RetryModel)
	}
	pullWorker(t, o, server.Credential, 204, nil)
	var pulled api.WorkerPull
	pullWorker(t, o, direct.Credential, 200, &pulled)
	if pulled.Lease.Job != job.ID || pulled.Job.ModelQuote == nil || pulled.Job.ModelQuote.ID != est.QuoteID {
		t.Fatalf("direct pull = job=%d quote=%+v", pulled.Lease.Job, pulled.Job.ModelQuote)
	}
}

func TestLegacyHostedStaleQuoteBecomesRetryable(t *testing.T) {
	o := newHostedRetryOrg(t, 0.05, nil)
	server1, server2 := attachOrgRunner(t, o, 1), attachOrgRunner(t, o, 2)

	// Failed pre-upgrade retry carrying ErrQuoteUnsupported and stale ModelQuote.
	failed := createFailedChatJob(t, o, 2.0, 0.20, "org-runner")
	if err := o.st.Update(failed.ID, func(it *factory.Item) error {
		it.Failure.Detail = "this provider request has no enforceable quote ceiling"
		it.Stages[1].Model, it.Stream.Phases[1].RetryModel = "wrong/model", "wrong/model"
		it.ModelQuote = &factory.JobModelQuote{ID: "stale-failed", Model: "wrong/model", USD: 0.2, BeforeUSD: 0.2}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	approveRetry(t, o, failed.ID, readJob(t, o, failed.ID).Version, "org/one-model", 0.2)
	got1, _ := o.st.Get(failed.ID)
	if got1.ModelQuote != nil || got1.Stream.Phases[1].RetryModel != "" || got1.Stages[1].Model != "org/one-model" || got1.Cap != 2.0 {
		t.Fatalf("failed legacy = quote=%v retryModel=%q stageModel=%q cap=%g",
			got1.ModelQuote, got1.Stream.Phases[1].RetryModel, got1.Stages[1].Model, got1.Cap)
	}
	var pulled api.WorkerPull
	pullWorker(t, o, server1.Credential, 200, &pulled)
	if pulled.Lease.Job != failed.ID || pulled.Job.ModelQuote != nil {
		t.Fatalf("pulled failed legacy = job=%d quote=%v", pulled.Lease.Job, pulled.Job.ModelQuote)
	}

	// Queued pre-upgrade retry with unused ModelQuote is not pulled stale, and becomes retryable.
	queued, err := o.st.Create(factory.Item{
		Repo: "acme/api", Title: "Queued legacy", State: factory.StateQueued, Assignee: "abir",
		Cap: 3.0, SpentBefore: 0.10, WorktreeMachine: "org-runner",
		ModelQuote: &factory.JobModelQuote{ID: "stale-queued", Model: "wrong/model", USD: 0.2, BeforeUSD: 0.1},
		Stages:     []factory.Stage{{Name: "plan", Kind: factory.StageChat, On: true}, {Name: "write", Kind: factory.StageChat, On: true, Model: "wrong/model"}},
		Stream: &factory.Stream{Cur: 1, Phases: []factory.Phase{
			{Name: "plan", Kind: factory.StageChat, State: factory.PhaseDone, Round: 1},
			{Name: "write", Kind: factory.StageChat, State: factory.PhasePending, RetryModel: "wrong/model", Round: 2},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pullWorker(t, o, server2.Credential, 204, nil)
	qview := readJob(t, o, queued.ID)
	if len(qview.RetryModels) != 1 || qview.RetryModels[0] != "org/one-model" {
		t.Fatalf("queued legacy RetryModels = %v; want [org/one-model]", qview.RetryModels)
	}
	approveRetry(t, o, queued.ID, qview.Version, "org/one-model", 0.2)
	got2, _ := o.st.Get(queued.ID)
	if got2.State != factory.StateQueued || got2.ModelQuote != nil || got2.Stream.Phases[1].RetryModel != "" ||
		got2.Stages[1].Model != "org/one-model" || got2.Cap != 3.0 {
		t.Fatalf("queued legacy after Try again = state=%s quote=%v retryModel=%q stageModel=%q cap=%g",
			got2.State, got2.ModelQuote, got2.Stream.Phases[1].RetryModel, got2.Stages[1].Model, got2.Cap)
	}
	pullWorker(t, o, server2.Credential, 200, &pulled)
	if pulled.Lease.Job != queued.ID || pulled.Job.ModelQuote != nil {
		t.Fatalf("pulled recovered legacy = job=%d quote=%v", pulled.Lease.Job, pulled.Job.ModelQuote)
	}
}

func TestHostedSendBackIsRefusedWithoutStateChange(t *testing.T) {
	sendBackCalls := 0
	o := newHostedRetryOrg(t, 0.05, func(int, string) error { sendBackCalls++; return nil })
	attachOrgRunner(t, o, 1)

	hosted, err := o.st.Create(factory.Item{
		Repo: "acme/api", Title: "Hosted proof", State: factory.StateLanded, Assignee: "abir",
		Cap: 3.0, WorktreeMachine: "org-runner",
		Stages: []factory.Stage{{Name: "proof", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone, Round: 1}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	before := readJob(t, o, hosted.ID)
	if before.Can.ProofSendBack || before.Can.RequestChanges {
		t.Fatalf("hosted proof offered ProofSendBack=%v RequestChanges=%v", before.Can.ProofSendBack, before.Can.RequestChanges)
	}
	rev := before.Version
	req := api.ProofSendBack{JobRetry: api.JobRetry{Rev: &rev, Model: "org/one-model", CapUSD: 0.2}, Words: "show restart"}
	for _, tc := range []struct {
		path string
		body any
	}{
		{"proof/send-back/estimate", req},
		{"proof/send-back", req},
		{"request_changes", map[string]any{"words": "show restart"}},
	} {
		msg := o.request(t, "POST", fmt.Sprintf("/v1/jobs/%d/%s", hosted.ID, tc.path), o.tokens["abir"], tc.body, 409, nil)
		if !strings.Contains(msg, hostedProofRefusalWords) {
			t.Fatalf("%s refusal = %q", tc.path, msg)
		}
	}
	if after := readJob(t, o, hosted.ID); after.Version != before.Version || after.State != before.State || sendBackCalls != 0 {
		t.Fatalf("hosted send-back mutated state: rev %d->%d state %s->%s calls=%d", before.Version, after.Version, before.State, after.State, sendBackCalls)
	}

	// Direct personal proof on the same org server still offers and quotes Send back.
	direct, err := o.st.Create(factory.Item{
		Repo: "acme/api", Title: "Direct proof", State: factory.StateLanded, Assignee: "abir",
		Cap: 3.0, WorktreeMachine: "abir-mac",
		ReportReceipts: []factory.WorkerReportReceipt{{Digest: "r1", Handle: "abir"}},
		Stages:         []factory.Stage{{Name: "proof", Kind: factory.StageChat, On: true}},
		Stream:         &factory.Stream{Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone, Round: 1}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	dv := readJob(t, o, direct.ID)
	drev := dv.Version
	var est api.TaskRetryEstimate
	o.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/proof/send-back/estimate", direct.ID), -1,
		api.ProofSendBack{JobRetry: api.JobRetry{Rev: &drev, Model: "test/retry", CapUSD: 0.2}, Words: "show restart"}, 200, &est)
	if !dv.Can.ProofSendBack || est.QuoteID == "" {
		t.Fatalf("direct proof ProofSendBack=%v quote=%q", dv.Can.ProofSendBack, est.QuoteID)
	}
}
