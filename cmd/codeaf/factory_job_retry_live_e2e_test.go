//go:build e2e

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestLiveFactoryJobRetryUsesApprovedModel(t *testing.T) {
	g, recorder, launch := liveFactoryLaunch(t)
	w := newFactoryWire(t, testFactoryHub(t))
	local := &w.backend.local
	local.githubHTTP = (&refusingGitHub{}).client()
	local.rules = func(context.Context, string, string) (pipeline.File, error) { return pipeline.File{}, os.ErrNotExist }
	local.parent = func() session.Config { return launch }
	local.seamHook = func(seam factory.Seam) factory.Seam {
		seam.GitHub = func(context.Context) (factory.GitHubLink, error) {
			return factory.GitHubLink{Login: "owner"}, nil
		}
		return seam
	}
	var status appwire.FactoryLocalStatus
	w.must("factory.local_start", map[string]any{"caller": "live"}, &status)
	if !status.Runner {
		t.Fatal("the Factory worker did not start")
	}
	host := local.host
	floor := host.floor
	if err := floor.SetCheckout("acme/api", g.workspace); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	failure := &factory.Failure{Step: "write", Code: factory.CodeToolError, Detail: "Earlier attempt failed", At: now}
	id, err := floor.Add(t.Context(), factory.Item{
		Title: "Write a greeting", Repo: "acme/api", Tier: factory.TierOwner, Cap: liveFactoryBudget,
		Assignee: "owner", State: factory.StateNew, Failure: failure,
		Stream: &factory.Stream{Started: now, Ended: now, Phases: []factory.Phase{
			{Name: "write", Kind: factory.StageChat, State: factory.PhaseFailed, Failure: failure, Round: 1, Started: now},
			{Name: "verify", Kind: factory.StageCheck, State: factory.PhasePending},
			{Name: factory.ApproveName, Kind: factory.StageGate, State: factory.PhasePending},
		}},
		Stages: []factory.Stage{
			{Name: "write", Kind: factory.StageChat, On: true, Until: "done",
				Ask: "Create RETRY.txt with the write tool, containing exactly hello and a newline. Then call stage_result with done true, findings 0, and a one-line output. Do nothing else."},
			{Name: "verify", Kind: factory.StageCheck, On: true, Ask: "grep -qx hello RETRY.txt"},
			{Name: factory.ApproveName, Kind: factory.StageGate, On: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := floor.Revision(id)
	if err != nil {
		t.Fatal(err)
	}
	call := func(path string, body any, out any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/v1/jobs/"+strconv.Itoa(id)+"/"+path, bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+host.token)
		w := httptest.NewRecorder()
		host.handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			var answer struct{ Error string }
			_ = json.Unmarshal(w.Body.Bytes(), &answer)
			t.Fatalf("%s returned %d (%s)", path, w.Code, answer.Error)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	input := api.JobRetry{Rev: &rev, Model: liveFactoryModel, CapUSD: .2}
	var quote api.TaskRetryEstimate
	call("retry/estimate", input, &quote)
	input.QuoteID = quote.QuoteID
	call("retry", input, nil)
	for deadline := time.Now().Add(liveFactoryWall); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
		item, err := floor.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if item.State == factory.StateLanded {
			if len(item.Stream.Phases[0].Rounds) == 0 || item.Cap > input.CapUSD {
				t.Fatal("retry lost the earlier round or its approved cap")
			}
			assertLiveRecorder(t, recorder)
			recorder.mu.Lock()
			t.Logf("%d calls with %s. Retry recorded %.8f USD.", recorder.calls, liveFactoryModel, recorder.cost)
			recorder.mu.Unlock()
			return
		}
		if item.Failure != nil || item.Question != "" {
			t.Fatalf("retry stopped at %s: failure=%+v question=%q", item.State, item.Failure, item.Question)
		}
	}
	t.Fatal("the Factory job retry did not reach approval")
}

func TestLiveFactoryProofSendBackUsesApprovedModel(t *testing.T) {
	const model = "deepseek/deepseek-v4.1-flash-1017"
	g, _, launch := liveFactoryLaunchModel(t, model, false)
	w := newFactoryWire(t, testFactoryHub(t))
	local := &w.backend.local
	local.githubHTTP = (&refusingGitHub{}).client()
	local.rules = func(context.Context, string, string) (pipeline.File, error) { return pipeline.File{}, os.ErrNotExist }
	local.parent = func() session.Config { return launch }
	local.seamHook = func(seam factory.Seam) factory.Seam {
		seam.GitHub = func(context.Context) (factory.GitHubLink, error) { return factory.GitHubLink{Login: "owner"}, nil }
		return seam
	}
	var status appwire.FactoryLocalStatus
	w.must("factory.local_start", map[string]any{"caller": "live"}, &status)
	if !status.Runner {
		t.Fatal("the Factory worker did not start")
	}
	floor := local.host.floor
	if err := floor.SetCheckout("acme/api", g.workspace); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	landed, err := floor.Create(factory.Item{
		Title: "Revise the proof", Repo: "acme/api", Tier: factory.TierOwner, Cap: liveFactoryBudget,
		Assignee: "owner", State: factory.StateLanded, Autonomy: factory.AutonomyManual,
		Stages: []factory.Stage{{Name: "proof", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Started: now, Ended: now, Phases: []factory.Phase{
			{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone, Round: 1},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	id := landed.ID
	rev, err := floor.Revision(id)
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{
		"connection": status.Factory, "job": id, "rev": rev, "model": model, "cap_usd": .2,
		"words": "Read the repository and report one concrete file you found. Then call stage_result with done true, findings 0 and a one-line output. Do not change files.",
	}
	var quote api.TaskRetryEstimate
	w.must("factory.proof_send_back_estimate", params, &quote)
	params["quote_id"] = quote.QuoteID
	w.must("factory.proof_send_back", params, nil)
	for deadline := time.Now().Add(liveFactoryWall); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
		item, err := floor.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if item.State == factory.StateLanded {
			uses := factory.ModelUses(item)
			if len(uses) != 1 || uses[0].Model != model || uses[0].Calls < 1 ||
				item.ModelQuote == nil || item.ModelQuote.ChargedUSD <= 0 || item.ModelQuote.ChargedUSD > .2 {
				t.Fatalf("unexpected model uses or quote settlement: %+v, %+v", uses, item.ModelQuote)
			}
			t.Logf("Proof landed after %d calls to %s, charging $%.6f", uses[0].Calls, model, item.ModelQuote.ChargedUSD)
			return
		}
		if item.Failure != nil || item.Question != "" {
			t.Fatalf("proof send-back stopped at %s: failure=%+v question=%q", item.State, item.Failure, item.Question)
		}
	}
	t.Fatal("the revised proof did not return to the approval gate")
}
