package serve_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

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
