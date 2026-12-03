package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

type stepEstimateEngine struct {
	factoryEngine
	request OrgRequest
}

func (e *stepEstimateEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, out any) error {
	e.request = req
	return json.Unmarshal([]byte(`{"repo":"acme/web","step":"build","models":null}`), out)
}

// factory.step_model_estimates reads one repository's step once, with the
// step's name escaped, and answers a list of models, never null; a bad
// repository or an empty step is never sent.
func TestStepModelEstimatesReadsOneStepOnce(t *testing.T) {
	e := &stepEstimateEngine{}
	out, err := methods["factory.step_model_estimates"].call(e, json.RawMessage(`{"factory":"f1","repo":"acme/web","step":"build & test"}`))
	if err != nil {
		t.Fatal(err)
	}
	if e.request.Method != http.MethodGet || e.request.Path != "/v1/repos/acme/web/step-estimates?step=build+%26+test" {
		t.Fatalf("request %+v", e.request)
	}
	if wire, _ := json.Marshal(out); !jsonHasEmptyModels(wire) {
		t.Fatalf("answer %s", wire)
	}
	for _, bad := range []string{`{"factory":"f1","repo":"acme","step":"build"}`, `{"factory":"f1","repo":"acme/web","step":" "}`} {
		e.request = OrgRequest{}
		if _, err := methods["factory.step_model_estimates"].call(e, json.RawMessage(bad)); err == nil || e.request.Path != "" {
			t.Fatalf("%s was sent", bad)
		}
	}
	if !slices.Contains(withFactoryRerunModelEstimateFeature(Hello{}, e).Features, FeatureFactoryRerunModelEstimate) {
		t.Fatal("hello does not announce factory.rerun_model_estimate")
	}
}

func jsonHasEmptyModels(wire []byte) bool {
	var got struct {
		Models *[]json.RawMessage `json:"models"`
	}
	return json.Unmarshal(wire, &got) == nil && got.Models != nil && len(*got.Models) == 0
}
