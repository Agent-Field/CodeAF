package appwire

import (
	"context"
	"encoding/json"
	"testing"
)

type reapproveEngine struct {
	factoryEngine
	got []FactoryJobReapproveParams
}

func (r *reapproveEngine) FactoryJobReapprove(_ context.Context, p FactoryJobReapproveParams) (FactoryJobActed, error) {
	r.got = append(r.got, p)
	return FactoryJobActed{Action: JobActReapprove, Job: p.Job}, nil
}

// THE OWNER'S RE-APPROVAL IS ON THE APP WIRE (integrator review of live8):
// factory.job_reapprove names the job, the step and the version read, and an
// engine that does not serve it neither registers nor announces it.
func TestJobReapproveIsRegisteredAnnouncedAndChecked(t *testing.T) {
	const name = "factory.job_reapprove"
	m, ok := methods[name]
	if !ok {
		t.Fatalf("%s is not registered", name)
	}
	params := `{"factory":"f","job":2,"step":" proof ","expect":{"version":4}}`
	for _, e := range []Engine{&fakeEngine{}, &factoryEngine{}} {
		if _, err := m.call(e, json.RawMessage(params)); wireCode(t, err) != CodeUnknownMethod {
			t.Errorf("%T: %v", e, err)
		}
		if h := withFactoryJobReapproveFeature(Hello{}, e); len(h.Features) != 0 {
			t.Errorf("%T announced %v", e, h.Features)
		}
	}
	e := &reapproveEngine{}
	for _, bad := range []string{
		`{"factory":"f","job":2,"step":"proof"}`,
		`{"factory":"f","job":2,"step":"  ","expect":{"version":4}}`,
	} {
		if _, err := m.call(e, json.RawMessage(bad)); wireCode(t, err) != CodeBadParams || len(e.got) != 0 {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	if _, err := m.call(e, json.RawMessage(params)); err != nil {
		t.Fatal(err)
	}
	if len(e.got) != 1 || e.got[0].Step != "proof" || *e.got[0].Expect.Version != 4 {
		t.Fatalf("handed %+v", e.got)
	}
	if h := withFactoryJobReapproveFeature(Hello{}, e); len(h.Features) != 1 || h.Features[0] != FeatureFactoryJobReapprove {
		t.Fatalf("announced %v", h.Features)
	}
}
