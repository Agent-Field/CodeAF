package serve_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

// A job retry under a one-model pin prices, names, binds and queues one
// model: the pin. When the pin moves before the quote is used, the retry
// needs a new quote.
func TestAPinnedJobRetryPricesNamesAndQueuesOneModel(t *testing.T) {
	f := newV2Jobs(t)
	f.h.Close()
	pin := "pin/first"
	f.cfg.TextModel = func(string) string { return pin }
	f.cfg.TaskCommentEstimate = func(_ context.Context, _, model, _ string) (float64, error) {
		if model != pin {
			t.Errorf("priced on %q; want the pin %q", model, pin)
		}
		return 0.05, nil
	}
	f.cfg.PullWait = time.Millisecond
	f.h = serve.New(f.seam, f.cfg)
	attachRetryRunner(t, f, "")
	stream := recordedRun()
	failure := &factory.Failure{Step: "write", Code: factory.CodeToolError, Detail: "provider failed"}
	stream.Phases[1].State = factory.PhaseFailed
	stream.Phases[1].Failure = failure
	it := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam", Stream: stream, Failure: failure, Cap: 4,
		Stages: []factory.Stage{{Name: "plan", Kind: factory.StageChat, On: true}, {Name: "write", Kind: factory.StageChat, On: true}}})
	rev := f.read(t, it).Version
	params := func(model, id string) string {
		return fmt.Sprintf(`{"rev":%d,"model":%q,"cap_usd":0.2,"quote_id":%q}`, rev, model, id)
	}
	estimate := func() api.TaskRetryEstimate {
		t.Helper()
		var q api.TaskRetryEstimate
		if err := json.Unmarshal(f.post(t, it, "retry/estimate", params(pin, ""), 200).Body.Bytes(), &q); err != nil {
			t.Fatal(err)
		}
		return q
	}
	f.person = "sam"
	f.post(t, it, "retry/estimate", params("person/pick", ""), 409)
	q := estimate()
	if q.Model != "pin/first" {
		t.Fatalf("the estimate names %q; want the priced pin", q.Model)
	}
	pin = "pin/second"
	f.post(t, it, "retry", params(pin, q.QuoteID), 409)
	q = estimate()
	f.post(t, it, "retry", params(pin, q.QuoteID), 200)
	got, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stages[1].Model != "pin/second" || got.ModelQuote == nil || got.ModelQuote.Model != "pin/second" {
		t.Fatalf("queued step model %q with quote %+v; want both the pin", got.Stages[1].Model, got.ModelQuote)
	}
}

func attachRetryRunner(t *testing.T, f *v2Jobs, model string) {
	t.Helper()
	attachAndPoll(t, f, api.WorkerAttach{Model: model}, true)
}

func attachAndPoll(t *testing.T, f *v2Jobs, worker api.WorkerAttach, modern bool) {
	t.Helper()
	f.clock.Add(int64(time.Second))
	worker.Name, worker.Handle = "laptop", "sam"
	body, err := json.Marshal(worker)
	if err != nil {
		t.Fatal(err)
	}
	w := verbRequest(f.h, "POST", "/v1/workers/attach", string(body))
	checkJSON(t, w, 201)
	var attached api.WorkerAttached
	if err := json.Unmarshal(w.Body.Bytes(), &attached); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/v1/workers/pull", nil)
	r.Header.Set("Authorization", "Bearer "+attached.Credential)
	if modern {
		r.Header.Set(api.QuotedRetryHeader, "1")
		r.Header.Set(api.WorkerModelQuoteHeader, "1")
	}
	w = httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatalf("idle pull = %d %s", w.Code, w.Body)
	}
}

func TestJobRetryModelsAndAdmissionFollowEligibleRunners(t *testing.T) {
	f := newV2Jobs(t)
	f.h.Close()
	pin := ""
	f.cfg.TextModel = func(string) string { return pin }
	f.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .05, nil }
	f.cfg.PullWait = time.Millisecond
	f.h = serve.New(f.seam, f.cfg)
	failure := &factory.Failure{Step: "write", Code: factory.CodeToolError}
	it := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam", WorktreeMachine: "laptop", Cap: 4, Failure: failure,
		Stages: []factory.Stage{{Name: "write", Kind: factory.StageChat, On: true}},
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "write", Kind: factory.StageChat, State: factory.PhaseFailed, Failure: failure}}}})
	rev := f.read(t, it).Version
	models := func(want string) {
		t.Helper()
		w := verbRequest(f.h, "GET", fmt.Sprintf("/v1/jobs/%d", it.ID), "")
		checkJSON(t, w, 200)
		var job map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil || string(job["retry_models"]) != want {
			t.Errorf("retry_models = %s, want %q (%v)", job["retry_models"], want, err)
		}
	}
	models("[]")
	checkJSON(t, verbRequest(f.h, "POST", "/v1/workers/attach", `{"name":"desktop","handle":"sam"}`), 201)
	checkJSON(t, verbRequest(f.h, "POST", "/v1/workers/attach", `{"name":"laptop","handle":"mei"}`), 201)
	models("[]")
	checkJSON(t, verbRequest(f.h, "POST", "/v1/workers/attach", `{"name":"laptop","handle":"sam","needs":"model"}`), 201)
	models("[]")
	attachRetryRunner(t, f, "")
	models("")
	body := func(id string) string {
		return fmt.Sprintf(`{"rev":%d,"model":"test/other","cap_usd":0.2,"quote_id":%q}`, rev, id)
	}
	var q api.TaskRetryEstimate
	if err := json.Unmarshal(f.post(t, it, "retry/estimate", body(""), 200).Body.Bytes(), &q); err != nil {
		t.Fatal(err)
	}
	refuse := func(words string) {
		t.Helper()
		for route, input := range map[string]string{"retry/estimate": body(""), "retry": body(q.QuoteID)} {
			if w := f.post(t, it, route, input, 409); !strings.Contains(w.Body.String(), words) {
				t.Errorf("%s refusal = %s, want %q", route, w.Body, words)
			}
		}
	}
	attachRetryRunner(t, f, "test/only")
	models(`["test/only"]`)
	refuse("test/only")
	pin = "test/other"
	models("[]")
	refuse("eligible runner")
	pin = "test/only"
	models(`["test/only"]`)
	f.clock.Add(int64(time.Hour))
	models("[]")
}

func TestRetryModelsRequireReadyCapableRegistrations(t *testing.T) {
	for _, tc := range []struct {
		name, model, want string
		legacy, needs     bool
	}{
		{"legacy pull", "", "[]", true, false},
		{"newer slot needs model", "test/ready", `["test/ready"]`, false, true},
		{"invalid model ID", "test model", "[]", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newV2Jobs(t)
			f.h.Close()
			f.cfg.PullWait = time.Millisecond
			f.cfg.TaskCommentEstimate = func(context.Context, string, string, string) (float64, error) { return .01, nil }
			f.h = serve.New(f.seam, f.cfg)
			failure := &factory.Failure{Step: "write", Code: factory.CodeToolError}
			it := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam", WorktreeMachine: "laptop", Cap: 4, Failure: failure,
				Stages: []factory.Stage{{Name: "write", Kind: factory.StageChat, On: true}},
				Stream: &factory.Stream{Phases: []factory.Phase{{Name: "write", Kind: factory.StageChat, State: factory.PhaseFailed, Failure: failure}}}})
			attachAndPoll(t, f, api.WorkerAttach{Model: tc.model}, !tc.legacy)
			if tc.needs {
				attachAndPoll(t, f, api.WorkerAttach{Needs: "model"}, true)
			}
			detail := f.read(t, it)
			if got, _ := json.Marshal(detail.RetryModels); string(got) != tc.want {
				t.Errorf("retry_models = %s, want %s", got, tc.want)
			}
			body := fmt.Sprintf(`{"rev":%d,"model":"test/ready","cap_usd":0.2}`, detail.Version)
			if tc.want == "[]" {
				f.post(t, it, "retry/estimate", body, 409)
				f.post(t, it, "retry", body, 409)
			} else {
				f.post(t, it, "retry/estimate", body, 200)
			}
		})
	}
}
