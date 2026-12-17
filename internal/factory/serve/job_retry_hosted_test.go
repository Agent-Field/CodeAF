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
	"github.com/Agent-Field/codeaf/internal/factory/lease"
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
	var direct, direct2 api.WorkerAttached
	o.request(t, "POST", "/v1/workers/attach", o.tokens["abir"], api.WorkerAttach{
		Name: "abir mac", Machine: "abir-mac", Handle: "abir", Slots: 2, Slot: 1,
	}, 201, &direct)
	o.request(t, "POST", "/v1/workers/attach", o.tokens["abir"], api.WorkerAttach{
		Name: "abir mac", Machine: "abir-mac", Handle: "abir", Slots: 2, Slot: 2,
	}, 201, &direct2)

	ambig := createFailedChatJob(t, o, 2.0, 0, "")
	av := readJob(t, o, ambig.ID)
	arev := av.Version
	msg := o.request(t, "POST", fmt.Sprintf("/v1/jobs/%d/retry/estimate", ambig.ID), o.tokens["abir"],
		api.JobRetry{Rev: &arev, Model: "test/retry", CapUSD: 0.2}, 409, nil)
	if !strings.Contains(msg, "Both an organization runner and a personal runner") || readJob(t, o, ambig.ID).Version != av.Version {
		t.Fatalf("ambiguous refusal = %q", msg)
	}

	// Mixed history (personal receipt plus door spend) still refuses when both runners are online.
	mixed := createFailedChatJob(t, o, 2.0, 0, "")
	if err := o.st.Update(mixed.ID, func(it *factory.Item) error {
		it.ReportReceipts = []factory.WorkerReportReceipt{{Digest: "m1", Handle: "abir"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := o.st.AddFactoryCall(store.FactoryCall{
		At: o.h.clock().UTC().Format("2006-01-02T15:04:05Z"), Job: mixed.ID, Repo: "acme/api",
		Model: "org/one-model", StartedBy: "abir", Service: FactoryRunner, CostUSD: 0.10, Key: "mixed-1",
	}); err != nil {
		t.Fatal(err)
	}
	mv := readJob(t, o, mixed.ID)
	mrev := mv.Version
	msg = o.request(t, "POST", fmt.Sprintf("/v1/jobs/%d/retry/estimate", mixed.ID), o.tokens["abir"],
		api.JobRetry{Rev: &mrev, Model: "test/retry", CapUSD: 0.2}, 409, nil)
	if !strings.Contains(msg, "Both an organization runner and a personal runner") || readJob(t, o, mixed.ID).Version != mv.Version {
		t.Fatalf("mixed-history refusal = %q", msg)
	}

	// A job that only ever ran on a personal runner routes direct even with an org runner online.
	personalOnly := createFailedChatJob(t, o, 4.0, 0, "")
	if err := o.st.Update(personalOnly.ID, func(it *factory.Item) error {
		it.ReportReceipts = []factory.WorkerReportReceipt{{Digest: "p1", Handle: "abir"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pv := readJob(t, o, personalOnly.ID)
	pest := approveRetry(t, o, personalOnly.ID, pv.Version, "test/retry", 0.2)
	pullWorker(t, o, server.Credential, 204, nil)
	var pulled api.WorkerPull
	pullWorker(t, o, direct.Credential, 200, &pulled)
	if pulled.Lease.Job != personalOnly.ID || pulled.Job.ModelQuote == nil || pulled.Job.ModelQuote.ID != pest.QuoteID {
		t.Fatalf("personal-only pull = job=%d quote=%+v", pulled.Lease.Job, pulled.Job.ModelQuote)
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
	pullWorker(t, o, direct2.Credential, 200, &pulled)
	if pulled.Lease.Job != job.ID || pulled.Job.ModelQuote == nil || pulled.Job.ModelQuote.ID != est.QuoteID {
		t.Fatalf("direct pull = job=%d quote=%+v", pulled.Lease.Job, pulled.Job.ModelQuote)
	}

	// Personal-only history with only the org runner live refuses with reconnect guidance.
	o.request(t, "POST", "/v1/runners/presence", direct.Credential, api.RunnerPresence{Asleep: true}, 200, nil)
	personalOffline := createFailedChatJob(t, o, 4.0, 0, "")
	if err := o.st.Update(personalOffline.ID, func(it *factory.Item) error {
		it.ReportReceipts = []factory.WorkerReportReceipt{{Digest: "p2", Handle: "abir"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pov := readJob(t, o, personalOffline.ID)
	porev := pov.Version
	msg = o.request(t, "POST", fmt.Sprintf("/v1/jobs/%d/retry/estimate", personalOffline.ID), o.tokens["abir"],
		api.JobRetry{Rev: &porev, Model: "test/retry", CapUSD: 0.2}, 409, nil)
	if !strings.Contains(msg, "This job ran on a personal runner. Reconnect that runner and try again.") || readJob(t, o, personalOffline.ID).Version != pov.Version {
		t.Fatalf("personal-only hosted-only refusal = %q", msg)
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

func TestHostedRetryLateBudgetSyncKeepsRaisedBudget(t *testing.T) {
	o := newHostedRetryOrg(t, 0.05, nil)
	attachOrgRunner(t, o, 1)
	it := createFailedChatJob(t, o, 2.0, 0.50, "org-runner")

	o.request(t, "POST", api.FactoryModelAccessPath, testRunnerToken, api.FactoryModelGrant{
		Job: it.ID, Repo: "acme/api", StartedBy: "abir", BudgetUSD: 2.0, Services: []string{FactoryRunner},
	}, 200, nil)
	o.h.factoryCapped([]api.FactoryModelGrant{{Job: it.ID}}, factoryLimit{kind: api.FactoryLimitJob, words: "capped"}, 0)

	approveRetry(t, o, it.ID, readJob(t, o, it.ID).Version, "org/one-model", 0.25)
	o.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/raise_budget", it.ID), -1, map[string]any{"budget": 5.0}, 200, nil)
	// Simulate the retry's sync (and an earlier raise's sync) landing after the raise committed.
	o.h.config.FactoryMeter.state.syncBudget(o.st, it.ID, true)
	o.h.config.FactoryMeter.state.syncBudget(o.st, it.ID, false)

	var state api.FactoryModelGrantState
	o.request(t, "GET", fmt.Sprintf("%s/%d", api.FactoryModelAccessPath, it.ID), testRunnerToken, nil, 200, &state)
	if state.State != api.FactoryGrantOpen || state.BudgetUSD != 5.0 {
		t.Fatalf("grant after late sync = state=%q budget=%g; want open, 5.0", state.State, state.BudgetUSD)
	}
}

func TestHostedStartNowHandoffOmitsQuoteAndDirectKeepsIt(t *testing.T) {
	handoff := func(t *testing.T, o *wsOrg, clientID string) (api.ChatHandoffQuote, api.JobCreated) {
		t.Helper()
		real := factory.LocalSeam(o.st, o.h.clock(), factory.WithRunner(lease.NewDoors(o.h.workers.desk)))
		o.h.seam.NewJob, o.h.seam.Launch, o.h.seam.NewJobQueued = real.NewJob, real.Launch, real.NewJobQueued
		assignee := "abir"
		body := api.NewJob{
			Repo: "acme/api", Title: "Handoff", Text: "Continue from chat",
			Source: "hand-off", FromRef: &factory.SourceRef{Kind: "agent", ID: "chat", Title: "Prior chat"},
			Assignee: &assignee, Start: "now",
		}
		post := func(path string, p api.NewJob, want int, out any) {
			raw, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
			r.RemoteAddr = "192.0.2.1:1234"
			r.Header.Set("Authorization", "Bearer "+o.tokens["abir"])
			r.Header.Set(api.JobCreateClientIDHeader, clientID)
			w := httptest.NewRecorder()
			o.h.ServeHTTP(w, r)
			if w.Code != want {
				t.Fatalf("POST %s = %d %s; want %d", path, w.Code, w.Body, want)
			}
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		var q api.ChatHandoffQuote
		post(api.ChatHandoffQuotePath, body, http.StatusOK, &q)
		body.HandoffQuote = q.ID
		var created api.JobCreated
		post("/v1/jobs", body, http.StatusCreated, &created)
		return q, created
	}

	// Only an org runner online: omit ModelQuote so the server runner pulls it under draft.Cap at the door.
	hosted := newHostedRetryOrg(t, 0.05, nil)
	server := attachOrgRunner(t, hosted, 1)
	hq, hmade := handoff(t, hosted, "6713e10a-fb0b-443e-b9b1-2b3f15cb4c53")
	hitem, err := hosted.st.Get(hmade.ID)
	if err != nil || hitem.State != factory.StateQueued || hitem.Cap != hq.CapUSD || hitem.Cap <= 0 || hitem.ModelQuote != nil {
		t.Fatalf("hosted handoff = state=%s cap=%g quote=%+v err=%v", hitem.State, hitem.Cap, hitem.ModelQuote, err)
	}
	var pulled api.WorkerPull
	pullWorker(t, hosted, server.Credential, 200, &pulled)
	if pulled.Lease.Job != hmade.ID || pulled.Job.ModelQuote != nil {
		t.Fatalf("hosted handoff pull = job=%d quote=%+v", pulled.Lease.Job, pulled.Job.ModelQuote)
	}

	// Only a personal direct runner online: keep the handoff ModelQuote unchanged.
	directOrg := newHostedRetryOrg(t, 0.05, nil)
	var direct api.WorkerAttached
	directOrg.request(t, "POST", "/v1/workers/attach", directOrg.tokens["abir"], api.WorkerAttach{
		Name: "abir mac", Machine: "abir-mac", Handle: "abir", Slots: 2,
	}, 201, &direct)
	dq, dmade := handoff(t, directOrg, "100c9875-444f-4ac5-acf5-d3b6d665988c")
	ditem, err := directOrg.st.Get(dmade.ID)
	if err != nil || ditem.ModelQuote == nil || ditem.ModelQuote.ID != dq.ID || ditem.ModelQuote.USD != dq.CapUSD {
		t.Fatalf("direct handoff = quote=%+v err=%v", ditem.ModelQuote, err)
	}
	pullWorker(t, directOrg, direct.Credential, 200, &pulled)
	if pulled.Lease.Job != dmade.ID || pulled.Job.ModelQuote == nil || pulled.Job.ModelQuote.ID != dq.ID {
		t.Fatalf("direct handoff pull = job=%d quote=%+v", pulled.Lease.Job, pulled.Job.ModelQuote)
	}

	// Ambiguous (both runners online): keep today's quote rather than guess.
	ambigServer := attachOrgRunner(t, directOrg, 1)
	aq, amade := handoff(t, directOrg, "1db2bf2a-c137-4c1e-b82f-d61eef2a9d03")
	aitem, err := directOrg.st.Get(amade.ID)
	if err != nil || aitem.ModelQuote == nil || aitem.ModelQuote.ID != aq.ID {
		t.Fatalf("ambiguous handoff = quote=%+v err=%v", aitem.ModelQuote, err)
	}
	pullWorker(t, directOrg, ambigServer.Credential, 204, nil)

	// Org runner registered but asleep: omit ModelQuote so it pulls once awake.
	asleepOrg := newHostedRetryOrg(t, 0.05, nil)
	asleepServer := attachOrgRunner(t, asleepOrg, 1)
	asleepOrg.request(t, "POST", "/v1/runners/presence", asleepServer.Credential, api.RunnerPresence{Asleep: true}, 200, nil)
	sq, smade := handoff(t, asleepOrg, "3f5f8c8a-8f0a-4a51-9b30-2c4df00e9c11")
	sitem, err := asleepOrg.st.Get(smade.ID)
	if err != nil || sitem.State != factory.StateQueued || sitem.Cap != sq.CapUSD || sitem.ModelQuote != nil {
		t.Fatalf("asleep org handoff = state=%s cap=%g quote=%+v err=%v", sitem.State, sitem.Cap, sitem.ModelQuote, err)
	}
	asleepOrg.request(t, "POST", "/v1/runners/presence", asleepServer.Credential, api.RunnerPresence{Asleep: false}, 200, nil)
	var asleepPulled api.WorkerPull
	pullWorker(t, asleepOrg, asleepServer.Credential, 200, &asleepPulled)
	if asleepPulled.Lease.Job != smade.ID || asleepPulled.Job.ModelQuote != nil {
		t.Fatalf("asleep org handoff pull = job=%d quote=%+v", asleepPulled.Lease.Job, asleepPulled.Job.ModelQuote)
	}

	// Org runner registered but past runnerOfflineAfter: omit ModelQuote so it pulls once live again.
	offlineOrg := newHostedRetryOrg(t, 0.05, nil)
	offlineServer := attachOrgRunner(t, offlineOrg, 1)
	offlineOrg.now = offlineOrg.now.Add(2 * offlineOrg.h.runnerOfflineAfter())
	oq, omade := handoff(t, offlineOrg, "8b9a32a2-9e6a-45e1-96f1-52b891dc24a4")
	oitem, err := offlineOrg.st.Get(omade.ID)
	if err != nil || oitem.State != factory.StateQueued || oitem.Cap != oq.CapUSD || oitem.ModelQuote != nil {
		t.Fatalf("offline org handoff = state=%s cap=%g quote=%+v err=%v", oitem.State, oitem.Cap, oitem.ModelQuote, err)
	}
	offlineOrg.request(t, "POST", "/v1/runners/presence", offlineServer.Credential, api.RunnerPresence{}, 200, nil)
	var offlinePulled api.WorkerPull
	pullWorker(t, offlineOrg, offlineServer.Credential, 200, &offlinePulled)
	if offlinePulled.Lease.Job != omade.ID || offlinePulled.Job.ModelQuote != nil {
		t.Fatalf("offline org handoff pull = job=%d quote=%+v", offlinePulled.Lease.Job, offlinePulled.Job.ModelQuote)
	}
}

func createQueuedQuotedJob(t *testing.T, o *wsOrg, capUSD, spentBefore float64, machine string, quote *factory.JobModelQuote) factory.Item {
	t.Helper()
	it, err := o.st.Create(factory.Item{
		Repo: "acme/api", Title: "Queued legacy quote", State: factory.StateQueued, Assignee: "abir",
		Cap: capUSD, SpentBefore: spentBefore, WorktreeMachine: machine, OverLimit: true,
		ModelQuote: quote,
		Stages: []factory.Stage{
			{Name: "plan", Kind: factory.StageChat, On: true},
			{Name: "write", Kind: factory.StageChat, On: true, Model: quote.Model},
		},
		Stream: &factory.Stream{Cur: 1, Phases: []factory.Phase{
			{Name: "plan", Kind: factory.StageChat, State: factory.PhaseDone, Round: 1},
			{Name: "write", Kind: factory.StageChat, State: factory.PhasePending, RetryModel: quote.Model, Round: 2},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func TestHostedStepRerunClearsUnusedQuoteAndLeases(t *testing.T) {
	o := newHostedRetryOrg(t, 0.05, nil)
	server1, server2 := attachOrgRunner(t, o, 1), attachOrgRunner(t, o, 2)

	// Queued legacy job with unused ModelQuote + RetryModel + OverLimit:
	// hosted runner cannot pull it until step rerun clears the stale quote.
	fromPlan := createQueuedQuotedJob(t, o, 3.0, 0.10, "org-runner", &factory.JobModelQuote{
		ID: "stale-plan", Model: "wrong/model", USD: 0.2, BeforeUSD: 0.1,
	})
	pullWorker(t, o, server1.Credential, 204, nil)

	view := readJob(t, o, fromPlan.ID)
	o.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/steps/plan/rerun", fromPlan.ID), -1,
		map[string]any{"expect": map[string]any{"version": view.Version}}, 200, nil)
	got, err := o.st.Get(fromPlan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ModelQuote != nil || got.Stream.Phases[0].RetryModel != "" || got.Stream.Phases[1].RetryModel != "" ||
		got.Stages[1].Model != "" || got.State != factory.StateQueued {
		t.Fatalf("after hosted plan rerun: state=%s quote=%+v retry=(%q,%q) writeModel=%q",
			got.State, got.ModelQuote, got.Stream.Phases[0].RetryModel, got.Stream.Phases[1].RetryModel, got.Stages[1].Model)
	}
	var pulled api.WorkerPull
	pullWorker(t, o, server1.Credential, 200, &pulled)
	if pulled.Lease.Job != fromPlan.ID || pulled.Job.ModelQuote != nil ||
		pulled.Job.Steps[0].RetryModel != "" || pulled.Job.Steps[1].RetryModel != "" {
		t.Fatalf("hosted pull after plan rerun = job=%d quote=%+v retry=(%q,%q)",
			pulled.Lease.Job, pulled.Job.ModelQuote, pulled.Job.Steps[0].RetryModel, pulled.Job.Steps[1].RetryModel)
	}

	// Rerun directly on the queued pending step also clears the stale quote and keeps plan done.
	fromWrite := createQueuedQuotedJob(t, o, 3.0, 0.10, "org-runner", &factory.JobModelQuote{
		ID: "stale-write", Model: "wrong/model", USD: 0.2, BeforeUSD: 0.1,
	})
	pullWorker(t, o, server2.Credential, 204, nil)
	wview := readJob(t, o, fromWrite.ID)
	o.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/steps/write/rerun", fromWrite.ID), -1,
		map[string]any{"expect": map[string]any{"version": wview.Version}}, 200, nil)
	got2, err := o.st.Get(fromWrite.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got2.ModelQuote != nil || got2.Stream.Phases[0].State != factory.PhaseDone ||
		got2.Stream.Phases[1].RetryModel != "" || got2.Stages[1].Model != "" {
		t.Fatalf("after hosted write rerun: quote=%+v plan=%s retry=%q writeModel=%q",
			got2.ModelQuote, got2.Stream.Phases[0].State, got2.Stream.Phases[1].RetryModel, got2.Stages[1].Model)
	}
	pullWorker(t, o, server2.Credential, 200, &pulled)
	if pulled.Lease.Job != fromWrite.ID || pulled.Job.ModelQuote != nil || pulled.Job.Steps[1].RetryModel != "" {
		t.Fatalf("hosted pull after write rerun = job=%d quote=%+v retry=%q",
			pulled.Lease.Job, pulled.Job.ModelQuote, pulled.Job.Steps[1].RetryModel)
	}

	// A model explicitly named in the rerun still wins (even when it matches the old quote model).
	named := createFailedChatJob(t, o, 2.0, 0.20, "org-runner")
	if err := o.st.Update(named.ID, func(it *factory.Item) error {
		it.Stages[1].Model, it.Stream.Phases[1].RetryModel = "wrong/model", "wrong/model"
		it.ModelQuote = &factory.JobModelQuote{ID: "stale-named", Model: "wrong/model", USD: 0.2, BeforeUSD: 0.2}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	o.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/steps/write/rerun", named.ID), -1,
		map[string]any{"model": "org/one-model"}, 200, nil)
	gotNamed, _ := o.st.Get(named.ID)
	if gotNamed.ModelQuote != nil || gotNamed.Stream.Phases[1].RetryModel != "" || gotNamed.Stages[1].Model != "org/one-model" {
		t.Fatalf("named model rerun = quote=%+v retry=%q stageModel=%q",
			gotNamed.ModelQuote, gotNamed.Stream.Phases[1].RetryModel, gotNamed.Stages[1].Model)
	}

	sameAsOld := createFailedChatJob(t, o, 2.0, 0.20, "org-runner")
	if err := o.st.Update(sameAsOld.ID, func(it *factory.Item) error {
		it.Stages[1].Model, it.Stream.Phases[1].RetryModel = "wrong/model", "wrong/model"
		it.ModelQuote = &factory.JobModelQuote{ID: "stale-same", Model: "wrong/model", USD: 0.2, BeforeUSD: 0.2}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	o.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/steps/write/rerun", sameAsOld.ID), -1,
		map[string]any{"model": "wrong/model"}, 200, nil)
	gotSame, _ := o.st.Get(sameAsOld.ID)
	if gotSame.ModelQuote != nil || gotSame.Stream.Phases[1].RetryModel != "" || gotSame.Stages[1].Model != "wrong/model" {
		t.Fatalf("named same-as-old rerun = quote=%+v retry=%q stageModel=%q",
			gotSame.ModelQuote, gotSame.Stream.Phases[1].RetryModel, gotSame.Stages[1].Model)
	}

	// Exhausted budget keeps today's refusal and clears nothing.
	exhausted := createQueuedQuotedJob(t, o, 1.0, 1.0, "org-runner", &factory.JobModelQuote{
		ID: "stale-exhausted", Model: "wrong/model", USD: 0.2, BeforeUSD: 1.0,
	})
	o.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/steps/plan/rerun", exhausted.ID), -1, map[string]any{}, 409, nil)
	gotEx, _ := o.st.Get(exhausted.ID)
	if gotEx.ModelQuote == nil || gotEx.ModelQuote.ID != "stale-exhausted" ||
		gotEx.Stream.Phases[1].RetryModel != "wrong/model" || gotEx.Stages[1].Model != "wrong/model" {
		t.Fatalf("exhausted budget mutated quote: quote=%+v retry=%q stageModel=%q",
			gotEx.ModelQuote, gotEx.Stream.Phases[1].RetryModel, gotEx.Stages[1].Model)
	}
}

func TestHostedStepRerunKeepsDirectAndUsedQuotes(t *testing.T) {
	// Direct route (live personal runner): step rerun keeps ModelQuote intact.
	directOrg := newHostedRetryOrg(t, 0.05, nil)
	var direct api.WorkerAttached
	directOrg.request(t, "POST", "/v1/workers/attach", directOrg.tokens["abir"], api.WorkerAttach{
		Name: "abir mac", Machine: "abir-mac", Handle: "abir", Slots: 2, Slot: 1,
	}, 201, &direct)
	directJob := createQueuedQuotedJob(t, directOrg, 3.0, 0.10, "abir-mac", &factory.JobModelQuote{
		ID: "direct-quote", Model: "direct/model", USD: 0.5, BeforeUSD: 0.1,
	})
	directOrg.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/steps/plan/rerun", directJob.ID), -1, map[string]any{}, 200, nil)
	gotDirect, _ := directOrg.st.Get(directJob.ID)
	if gotDirect.ModelQuote == nil || gotDirect.ModelQuote.ID != "direct-quote" || gotDirect.Stages[1].Model != "direct/model" {
		t.Fatalf("direct rerun dropped quote: quote=%+v writeModel=%q", gotDirect.ModelQuote, gotDirect.Stages[1].Model)
	}
	var pulled api.WorkerPull
	pullWorker(t, directOrg, direct.Credential, 200, &pulled)
	if pulled.Lease.Job != directJob.ID || pulled.Job.ModelQuote == nil || pulled.Job.ModelQuote.ID != "direct-quote" {
		t.Fatalf("direct pull after rerun = job=%d quote=%+v", pulled.Lease.Job, pulled.Job.ModelQuote)
	}

	// Direct route on a failed step also keeps RetryModel and ModelQuote.
	directFailed := createFailedChatJob(t, directOrg, 3.0, 0.10, "abir-mac")
	if err := directOrg.st.Update(directFailed.ID, func(it *factory.Item) error {
		it.Stages[1].Model, it.Stream.Phases[1].RetryModel = "direct/model", "direct/model"
		it.ModelQuote = &factory.JobModelQuote{ID: "direct-failed", Model: "direct/model", USD: 0.5, BeforeUSD: 0.1}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	directOrg.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/steps/write/rerun", directFailed.ID), -1, map[string]any{}, 200, nil)
	gotDirectFailed, _ := directOrg.st.Get(directFailed.ID)
	if gotDirectFailed.ModelQuote == nil || gotDirectFailed.ModelQuote.ID != "direct-failed" ||
		gotDirectFailed.Stream.Phases[1].RetryModel != "direct/model" {
		t.Fatalf("direct failed rerun dropped quote/retry: quote=%+v retry=%q",
			gotDirectFailed.ModelQuote, gotDirectFailed.Stream.Phases[1].RetryModel)
	}

	// Hosted-only org: a charged quote (ChargedUSD > 0) or held quote (Hold != "") is never cleared silently.
	hostedOrg := newHostedRetryOrg(t, 0.05, nil)
	attachOrgRunner(t, hostedOrg, 1)

	charged := createQueuedQuotedJob(t, hostedOrg, 3.0, 0.10, "org-runner", &factory.JobModelQuote{
		ID: "charged-quote", Model: "wrong/model", USD: 0.5, BeforeUSD: 0.1, ChargedUSD: 0.05,
	})
	hostedOrg.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/steps/plan/rerun", charged.ID), -1, map[string]any{}, 200, nil)
	gotCharged, _ := hostedOrg.st.Get(charged.ID)
	if gotCharged.ModelQuote == nil || gotCharged.ModelQuote.ID != "charged-quote" || gotCharged.ModelQuote.ChargedUSD != 0.05 {
		t.Fatalf("charged quote was cleared: quote=%+v", gotCharged.ModelQuote)
	}

	held := createQueuedQuotedJob(t, hostedOrg, 3.0, 0.10, "org-runner", &factory.JobModelQuote{
		ID: "held-quote", Model: "wrong/model", USD: 0.5, BeforeUSD: 0.1, Hold: "in-flight",
	})
	hostedOrg.do(t, "abir", "POST", fmt.Sprintf("/v1/jobs/%d/steps/plan/rerun", held.ID), -1, map[string]any{}, 200, nil)
	gotHeld, _ := hostedOrg.st.Get(held.ID)
	if gotHeld.ModelQuote == nil || gotHeld.ModelQuote.ID != "held-quote" || gotHeld.ModelQuote.Hold != "in-flight" {
		t.Fatalf("held quote was cleared: quote=%+v", gotHeld.ModelQuote)
	}
}
