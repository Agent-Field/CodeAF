package serve_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A REPOSITORY'S STEP SAYS WHAT ONE TRY WILL LIKELY COST ON EACH MODEL, as a
// labelled estimate from the finished tries the caller can see; a step with
// no history answers no models, and the route takes step once.
func TestARepositorysStepEstimatesATryPerModel(t *testing.T) {
	f := newOffFloor(t, "acme/web")
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	f.create(t, factory.Item{Repo: "acme/web", Num: 5, State: factory.StateLanded, Stream: &factory.Stream{Phases: []factory.Phase{{
		Name: "build", State: factory.PhaseDone, Round: 1, RoundCosts: map[int]float64{1: .3},
		RoundModelCosts: map[int]map[string]float64{1: {"deepseek/deepseek-v4.1-flash": .3}},
		Rounds:          []factory.RoundLine{{Round: 1, At: at}}}}}})

	w := verbRequest(f.h, "GET", "/v1/repos/acme/web/step-estimates?step=build", "")
	checkJSON(t, w, 200)
	var got api.StepModelEstimates
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Step != "build" || len(got.Models) != 1 {
		t.Fatalf("answer %s", w.Body.String())
	}
	e := got.Models[0]
	if e.Model != "deepseek/deepseek-v4.1-flash" || e.Estimate.USD != .3 || !e.Estimate.Estimate || e.Estimate.Basis.Rounds != 1 || !e.Estimate.Basis.Since.Equal(at) {
		t.Fatalf("estimate %+v", e)
	}

	w = verbRequest(f.h, "GET", "/v1/repos/acme/web/step-estimates?step=deploy", "")
	checkJSON(t, w, 200)
	if body := w.Body.String(); !json.Valid([]byte(body)) || !strings.Contains(body, `"models":[]`) {
		t.Fatalf("a step with no history answers %s", body)
	}
	checkJSON(t, verbRequest(f.h, "GET", "/v1/repos/acme/web/step-estimates", ""), 422)
	checkJSON(t, verbRequest(f.h, "GET", "/v1/repos/acme/web/step-estimates?step=a&step=b", ""), 422)
}
