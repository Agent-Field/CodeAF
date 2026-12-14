package serve_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

func TestJobRetryQuotesExactRevisionAndRetainsEarlierRounds(t *testing.T) {
	f := newV2Jobs(t)
	f.h.Close()
	f.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) {
		return 0.05, nil
	}
	f.cfg.PullWait = time.Millisecond
	f.h = serve.New(f.seam, f.cfg)
	attachAndPoll(t, f, api.WorkerAttach{}, true)
	stream := recordedRun()
	failure := &factory.Failure{Step: "write", Code: factory.CodeToolError, Detail: "provider failed"}
	stream.Phases[1].State = factory.PhaseFailed
	stream.Phases[1].Failure = failure
	it := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam", Stream: stream, Failure: failure, Cap: 4,
		Stages: []factory.Stage{{Name: "plan", Kind: factory.StageChat, On: true}, {Name: "write", Kind: factory.StageChat, On: true}}})
	rev := f.read(t, it).Version
	params := func(rev int, cap float64, id string) string {
		return fmt.Sprintf(`{"rev":%d,"model":"test/retry","cap_usd":%g,"quote_id":%q}`, rev, cap, id)
	}
	f.person = "mei"
	f.post(t, it, "retry/estimate", params(rev, .2, ""), 403)
	f.person = "sam"
	w := f.post(t, it, "retry/estimate", params(rev, .2, ""), 200)
	var q api.TaskRetryEstimate
	if err := json.Unmarshal(w.Body.Bytes(), &q); err != nil || q.QuoteID == "" {
		t.Fatalf("invalid estimate: %v", err)
	}
	f.post(t, it, "retry", params(rev, .3, q.QuoteID), 409)
	f.post(t, it, "retry", params(rev, .2, q.QuoteID), 200)
	f.post(t, it, "retry", params(rev, .2, q.QuoteID), 412)
	got, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != factory.StateQueued || got.Stages[1].Model != "test/retry" ||
		got.ModelQuote == nil || got.ModelQuote.ID != q.QuoteID || got.ModelQuote.Model != "test/retry" || got.ModelQuote.USD != .2 ||
		got.Cap > factory.JobLifetimeSpent(got)+.2 || got.Stream.Phases[0].State != stream.Phases[0].State ||
		len(got.Stream.Phases[1].Rounds) == 0 {
		t.Fatalf("retry lost earlier rounds or cap: %+v", got)
	}
	desk, err := lease.Open(f.st, f.cfg.LeaseOptions)
	if err != nil {
		t.Fatal(err)
	}
	if held, err := desk.Pull(lease.Worker{ID: "old-worker", Handle: "sam"}); !errors.Is(err, lease.ErrNoJob) {
		t.Fatalf("worker without quoted retry support got job %d, err %v", held.Job, err)
	}
}

func TestJobRetryEstimateRefusesAStepThatCannotUseTheApprovedModel(t *testing.T) {
	f := newV2Jobs(t)
	f.h.Close()
	f.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) {
		t.Error("priced a step that does not run a conversation")
		return .05, nil
	}
	f.cfg.PullWait = time.Millisecond
	f.h = serve.New(f.seam, f.cfg)
	attachAndPoll(t, f, api.WorkerAttach{}, true)
	failure := &factory.Failure{Step: "verify", Code: factory.CodeToolError, Detail: "command failed"}
	stage := factory.Stage{Name: failure.Step, Kind: factory.StageCheck, On: true}
	it := f.create(t, factory.Item{
		State: factory.StateNew, Assignee: "sam", Failure: failure, Cap: 4, Stages: []factory.Stage{stage},
		Stream: &factory.Stream{Phases: []factory.Phase{
			{Name: stage.Name, State: factory.PhaseFailed, Kind: stage.Kind, Failure: failure, Round: 1},
		}},
	})
	f.post(t, it, "retry/estimate", fmt.Sprintf(`{"rev":%d,"model":"test/retry","cap_usd":0.2}`, f.read(t, it).Version), 409)
}

func TestProofSendBackRequiresQuoteForExactReviewNote(t *testing.T) {
	f := newV2Jobs(t)
	f.h.Close()
	f.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .05, nil }
	f.cfg.PullWait = time.Millisecond
	f.h = serve.New(f.seam, f.cfg)
	attachAndPoll(t, f, api.WorkerAttach{}, true)
	it := f.create(t, factory.Item{State: factory.StateLanded, Assignee: "sam", Cap: 3, Stream: &factory.Stream{
		Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone}},
	}})
	rev := f.read(t, it).Version
	params := func(words, quote string) string {
		return fmt.Sprintf(`{"rev":%d,"model":"test/retry","cap_usd":0.2,"words":%q,"quote_id":%q}`, rev, words, quote)
	}
	f.post(t, it, "proof/send-back", params("show the test", ""), 409)
	f.person = "mei"
	f.post(t, it, "proof/send-back/estimate", params("show the test", ""), 403)
	f.person = "sam"
	w := f.post(t, it, "proof/send-back/estimate", params("show the test", ""), 200)
	var q api.TaskRetryEstimate
	if err := json.Unmarshal(w.Body.Bytes(), &q); err != nil || q.QuoteID == "" {
		t.Fatalf("estimate: %s (%v)", w.Body, err)
	}
	f.post(t, it, "proof/send-back", params("change the implementation", q.QuoteID), 409)
	f.post(t, it, "proof/send-back", params("show the test", q.QuoteID), 200)
	got, err := f.st.Get(it.ID)
	if err != nil || got.State != factory.StateQueued || got.ModelQuote == nil || got.ModelQuote.USD != .2 ||
		got.Stream.Phases[got.Stream.Cur].Note != "show the test" || got.Stream.Phases[got.Stream.Cur].RetryModel != "test/retry" {
		t.Fatalf("proof send-back: %+v (%v)", got, err)
	}
}

func TestProofQuoteReturnsCommittedWhenAuditAppendFails(t *testing.T) {
	f := newV2Jobs(t)
	f.h.Close()
	f.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .05, nil }
	f.cfg.PullWait = time.Millisecond
	f.h = serve.New(f.seam, f.cfg)
	attachAndPoll(t, f, api.WorkerAttach{}, true)
	it := f.create(t, factory.Item{State: factory.StateLanded, Assignee: "sam", Cap: 3, Stream: &factory.Stream{
		Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone}},
	}})
	rev := f.read(t, it).Version
	input := func(id string) string {
		return fmt.Sprintf(`{"rev":%d,"model":"test/retry","cap_usd":0.2,"words":"show the test","quote_id":%q}`, rev, id)
	}
	w := f.post(t, it, "proof/send-back/estimate", input(""), 200)
	var q api.TaskRetryEstimate
	if err := json.Unmarshal(w.Body.Bytes(), &q); err != nil {
		t.Fatal(err)
	}
	events := filepath.Join(f.st.Root(), "events.jsonl")
	if err := os.Rename(events, events+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(events, 0700); err != nil {
		t.Fatal(err)
	}
	f.post(t, it, "proof/send-back", input(q.QuoteID), 200)
	got, err := f.st.Get(it.ID)
	if err != nil || got.State != factory.StateQueued || got.ModelQuote == nil || got.ModelQuote.ID != q.QuoteID {
		t.Fatalf("committed job: %+v %v", got, err)
	}
}

func TestNativeProofCapabilityRequiresPricingAndAnEnforceableRoute(t *testing.T) {
	f := newV2Jobs(t)
	job := factory.Item{State: factory.StateLanded, Assignee: "sam", Cap: 3, Stream: &factory.Stream{
		Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone}},
	}}
	it := f.create(t, job)
	if got := f.read(t, it); got.Can.RequestChanges || got.Can.ProofSendBack {
		t.Fatal("unpriced native proof offered changes")
	}
	f.h.Close()
	f.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .05, nil }
	f.cfg.PullWait = time.Millisecond
	f.h = serve.New(f.seam, f.cfg)
	attachAndPoll(t, f, api.WorkerAttach{}, true)
	if got := f.read(t, f.create(t, job)); !got.Can.ProofSendBack || got.Can.RequestChanges {
		t.Fatal("priced native proof did not offer its own quoted action")
	}
	job.RunOn = "elsewhere"
	if got := f.read(t, f.create(t, job)); got.Can.RequestChanges || got.Can.ProofSendBack {
		t.Fatal("unmetered proof offered changes")
	}
}
