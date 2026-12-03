package appwire

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type pipelinePerformanceEngine struct {
	factoryEngine
	got []FactoryPipelinePerformanceParams
}

func (r *pipelinePerformanceEngine) FactoryPipelinePerformance(_ context.Context, p FactoryPipelinePerformanceParams) (FactoryPipelinePerformance, error) {
	r.got = append(r.got, p)
	return FactoryPipelinePerformance{Factory: p.Factory, PipelineRecords: api.PipelineRecords{From: p.From, To: p.To}}, nil
}

// A PIPELINE'S RECORD IS ON THE APP WIRE (Design 2 sweep F08): the library's
// pipeline names a range of days, and an engine that does not serve the read
// neither registers it as served nor announces it.
func TestPipelinePerformanceIsRegisteredAnnouncedAndChecked(t *testing.T) {
	const name = "factory.pipeline_performance"
	m, ok := methods[name]
	if !ok {
		t.Fatalf("%s is not registered", name)
	}
	params := `{"factory":"f","from":" 2026-11-01 ","to":"2026-11-30"}`
	for _, e := range []Engine{&fakeEngine{}, &factoryEngine{}} {
		if _, err := m.call(e, json.RawMessage(params)); wireCode(t, err) != CodeUnknownMethod {
			t.Errorf("%T: %v", e, err)
		}
		if h := withFactoryPipelinePerformanceFeature(Hello{}, e); len(h.Features) != 0 {
			t.Errorf("%T announced %v", e, h.Features)
		}
	}
	e := &pipelinePerformanceEngine{}
	for _, bad := range []string{
		`{"factory":"f","from":"2026-11-30","to":"2026-11-01"}`,
		`{"factory":"f","from":"yesterday","to":"2026-11-01"}`,
	} {
		if _, err := m.call(e, json.RawMessage(bad)); wireCode(t, err) != CodeBadParams || len(e.got) != 0 {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	out, err := m.call(e, json.RawMessage(params))
	if err != nil {
		t.Fatal(err)
	}
	if len(e.got) != 1 || e.got[0].From != "2026-11-01" {
		t.Fatalf("handed %+v", e.got)
	}
	if got := out.(*FactoryPipelinePerformance); got.Pipelines == nil {
		t.Fatalf("pipelines is null, want []")
	}
	if h := withFactoryPipelinePerformanceFeature(Hello{}, e); len(h.Features) != 1 || h.Features[0] != FeatureFactoryPipelinePerformance {
		t.Fatalf("announced %v", h.Features)
	}
}
