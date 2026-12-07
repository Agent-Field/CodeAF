package appwire

import (
	"encoding/json"
	"testing"
)

// THIS ROUND OR FROM ROUND 1 is factory.job_step_rerun with `from` where the
// engine announces factory.job_step_rerun_from: "round" and "start" are
// carried, any other scope is refused before the engine is asked, and a step
// stop takes no scope.
func TestAStepRerunCanNameItsScope(t *testing.T) {
	if h := withFactoryJobStepRerunFromFeature(Hello{}, &factoryEngine{}); len(h.Features) != 0 {
		t.Fatalf("a factory without actions announced %v", h.Features)
	}
	if h := withFactoryJobStepRerunFromFeature(Hello{}, &actorEngine{}); len(h.Features) != 1 || h.Features[0] != FeatureFactoryJobStepRerunFrom {
		t.Fatalf("an actor announced %v", h.Features)
	}
	eng := &actorEngine{}
	call := func(name, params string) error {
		_, err := methods[name].call(eng, json.RawMessage(params))
		return err
	}
	for _, from := range []string{"round", "start"} {
		if err := call("factory.job_step_rerun", `{"factory":"f","job":1,"step":"build",`+guard+`,"from":"`+from+`"}`); err != nil {
			t.Fatalf("from %s: %v", from, err)
		}
	}
	if p := eng.got[1].(FactoryJobStepParams); p.From != "start" || p.Step != "build" {
		t.Fatalf("rerun: %+v", p)
	}
	if err := call("factory.job_step_rerun", `{"factory":"f","job":1,"step":"build",`+guard+`,"from":"sideways"}`); wireCode(t, err) != CodeBadParams {
		t.Fatalf("an unknown scope: %v", err)
	}
	if err := call("factory.job_step_stop", `{"factory":"f","job":1,"step":"build",`+guard+`,"from":"start"}`); wireCode(t, err) != CodeBadParams {
		t.Fatalf("a stop with a scope: %v", err)
	}
	if len(eng.got) != 2 {
		t.Fatalf("a refused call reached the engine: %d", len(eng.got))
	}
}
