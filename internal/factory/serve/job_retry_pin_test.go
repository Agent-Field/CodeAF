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
	f.h = serve.New(f.seam, f.cfg)
	attachRetryRunner(t, f)
	stream := recordedRun()
	failure := &factory.Failure{Step: "write", Code: factory.CodeToolError, Detail: "provider failed"}
	stream.Phases[1].State = factory.PhaseFailed
	stream.Phases[1].Failure = failure
	it := f.create(t, factory.Item{State: factory.StateNew, Assignee: "sam", Stream: stream, Failure: failure, Cap: 4,
		Stages: []factory.Stage{{Name: "plan", Kind: factory.StageChat, On: true}, {Name: "write", Kind: factory.StageChat, On: true}}})
	rev := f.read(t, it).Version
	params := func(id string) string {
		return fmt.Sprintf(`{"rev":%d,"model":"person/pick","cap_usd":0.2,"quote_id":%q}`, rev, id)
	}
	estimate := func() api.TaskRetryEstimate {
		t.Helper()
		var q api.TaskRetryEstimate
		if err := json.Unmarshal(f.post(t, it, "retry/estimate", params(""), 200).Body.Bytes(), &q); err != nil {
			t.Fatal(err)
		}
		return q
	}
	f.person = "sam"
	q := estimate()
	if q.Model != "pin/first" {
		t.Fatalf("the estimate names %q; want the priced pin", q.Model)
	}
	pin = "pin/second"
	f.post(t, it, "retry", params(q.QuoteID), 409)
	q = estimate()
	f.post(t, it, "retry", params(q.QuoteID), 200)
	got, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stages[1].Model != "pin/second" || got.ModelQuote == nil || got.ModelQuote.Model != "pin/second" {
		t.Fatalf("queued step model %q with quote %+v; want both the pin", got.Stages[1].Model, got.ModelQuote)
	}
}

func hostedRetryFactory(t *testing.T, pin string) (*v2Jobs, func(string, string)) {
	t.Helper()
	const token = "cfs_runner-test-token-000000000000"
	f := newV2Jobs(t)
	f.h.Close()
	f.cfg.FactoryMeter = &serve.FactoryMeterConfig{Services: map[string]string{serve.FactoryRunner: token}}
	f.cfg.TaskCommentEstimate = func(_ context.Context, _, model, _ string) (float64, error) {
		if model != pin {
			t.Errorf("priced %s instead of %s", model, pin)
		}
		return .05, nil
	}
	f.h = serve.New(f.seam, f.cfg)
	attach := func(machine, model string) {
		t.Helper()
		f.clock.Add(1)
		req := httptest.NewRequest("POST", "/v1/workers/attach", strings.NewReader(fmt.Sprintf(`{"name":%q,"machine":%q,"model":%q}`, machine, machine, model)))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		checkJSON(t, w, 201)
	}
	return f, attach
}

func TestRetryModelsIntersectServerAndRunnerPins(t *testing.T) {
	const pin = "vendor/first"
	f, attach := hostedRetryFactory(t, pin)
	f.h.Close()
	f.cfg.TextModel = func(string) string { return pin }
	f.h = serve.New(f.seam, f.cfg)
	attach("first", pin)
	attach("second", "vendor/second")
	it := f.create(t, factory.Item{State: factory.StateLanded, Assignee: "sam", Cap: 4, Stream: &factory.Stream{
		Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone}},
	}})
	job := f.read(t, it)
	if len(job.RetryModels) != 1 || job.RetryModels[0] != pin {
		t.Errorf("offered %v, want only %s", job.RetryModels, pin)
	}
	estimate := func(model string, status int) {
		t.Helper()
		f.post(t, it, "proof/send-back/estimate", fmt.Sprintf(`{"rev":%d,"model":%q,"cap_usd":0.2,"words":"show the test"}`, job.Version, model), status)
	}
	estimate(pin, 200)
	estimate("vendor/second", 409)
	attach("first", "vendor/second")
	job = f.read(t, it)
	if job.RetryModels == nil || len(job.RetryModels) != 0 {
		t.Errorf("disjoint pins must give an explicit empty menu, got %#v", job.RetryModels)
	}
	estimate(pin, 409)
}

func TestHostedRunnerRetryModel(t *testing.T) {
	const pin = "deepseek/deepseek-v4-flash-0731"
	f, attach := hostedRetryFactory(t, pin)
	attach("retired", "old/model")
	f.clock.Add(int64(24 * time.Hour))
	attach("hosted", pin)
	for _, action := range []string{"retry", "proof/send-back"} {
		t.Run(action, func(t *testing.T) {
			failure := &factory.Failure{Step: "write", Code: factory.CodeToolError, Detail: "provider failed"}
			item := factory.Item{State: factory.StateNew, Assignee: "sam", Cap: 4, Stream: recordedRun(), Failure: failure,
				Stages: []factory.Stage{{Name: "plan", Kind: factory.StageChat, On: true}, {Name: "write", Kind: factory.StageChat, On: true}}}
			item.Stream.Phases[1].State, item.Stream.Phases[1].Failure = factory.PhaseFailed, failure
			note := ""
			if action != "retry" {
				item = factory.Item{State: factory.StateLanded, Assignee: "sam", Cap: 4, Stream: &factory.Stream{Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone}}}}
				note = `,"words":"show the test"`
				attach("elsewhere", "other/pick")
				item.WorktreeMachine = "hosted"
			}
			it := f.create(t, item)
			job := f.read(t, it)
			if len(job.RetryModels) != 1 || job.RetryModels[0] != pin {
				t.Errorf("retry menu = %v, want only %s", job.RetryModels, pin)
			}
			params := func(model, id string) string {
				return fmt.Sprintf(`{"rev":%d,"model":%q,"cap_usd":0.2,"quote_id":%q%s}`, job.Version, model, id, note)
			}
			var q api.TaskRetryEstimate
			if err := json.Unmarshal(f.post(t, it, action+"/estimate", params(pin, ""), 200).Body.Bytes(), &q); err != nil || q.Model != pin || q.QuoteID == "" {
				t.Fatalf("estimate = %+v, %v", q, err)
			}
			for _, suffix := range []string{"/estimate", ""} {
				refused := f.post(t, it, action+suffix, params("other/pick", q.QuoteID), 409)
				if !strings.Contains(refused.Body.String(), pin) {
					t.Errorf("refusal omitted runner model: %s", refused.Body)
				}
			}
			attach("hosted", "moved/model")
			f.post(t, it, action, params(pin, q.QuoteID), 409)
			attach("hosted", pin)
			f.post(t, it, action, params(pin, q.QuoteID), 200)
			got, err := f.st.Get(it.ID)
			if err != nil || got.ModelQuote == nil || got.ModelQuote.Model != pin || got.Stream.Phases[got.Stream.Cur].RetryModel != pin {
				t.Fatalf("queued quote = %+v, %v", got.ModelQuote, err)
			}
		})
	}
}

func TestRetryModelsRequireAnEligibleMachine(t *testing.T) {
	const model = "vendor/first"
	f, attach := hostedRetryFactory(t, model)
	attach("other", "")
	it := f.create(t, factory.Item{State: factory.StateLanded, Assignee: "sam", Cap: 4, WorktreeMachine: "home", Stream: &factory.Stream{
		Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone}},
	}})
	for _, pin := range []string{"", model} {
		f.h.Close()
		f.cfg.TextModel = func(requested string) string {
			if pin != "" {
				return pin
			}
			return requested
		}
		f.h = serve.New(f.seam, f.cfg)
		job := f.read(t, it)
		if job.RetryModels == nil || len(job.RetryModels) != 0 {
			t.Errorf("server pin %q, choices %#v", pin, job.RetryModels)
		}
		for _, suffix := range []string{"", "/estimate"} {
			refused := f.post(t, it, "proof/send-back"+suffix, fmt.Sprintf(`{"rev":%d,"model":%q,"cap_usd":0.2,"words":"show the test"}`, job.Version, model), 409)
			if !strings.Contains(refused.Body.String(), "runner") {
				t.Errorf("missing runner refusal: %s", refused.Body)
			}
		}
	}
	f.h.Close()
	f.cfg.TextModel = nil
	f.h = serve.New(f.seam, f.cfg)
	attach("home", "")
	if job := f.read(t, it); job.RetryModels != nil {
		t.Errorf("unrestricted choices %#v", job.RetryModels)
	}
}
