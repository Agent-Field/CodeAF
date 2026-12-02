package appwire

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type stepMessageEngine struct {
	factoryEngine
	got []FactoryJobStepMessageParams
}

func (s *stepMessageEngine) FactoryJobStepMessage(_ context.Context, p FactoryJobStepMessageParams) (FactoryJobStepMessageSent, error) {
	s.got = append(s.got, p)
	return FactoryJobStepMessageSent{Factory: p.Factory, Job: p.Job, Step: p.Step, ID: "step_1"}, nil
}

// A PERSON'S MESSAGE TO A RUNNING STEP IS ON THE APP WIRE:
// factory.job_step_message names a job's step and the words; an engine that
// does not serve it neither registers it as served nor announces it.
func TestJobStepMessageIsRegisteredAnnouncedAndChecked(t *testing.T) {
	const name = "factory.job_step_message"
	m, ok := methods[name]
	if !ok {
		t.Fatalf("%s is not registered", name)
	}
	params := `{"factory":"f","job":2,"step":" write ","text":" use the new loader "}`
	for _, e := range []Engine{&fakeEngine{}, &factoryEngine{}} {
		if _, err := m.call(e, json.RawMessage(params)); wireCode(t, err) != CodeUnknownMethod {
			t.Errorf("%T: %v", e, err)
		}
		if h := withFactoryJobStepMessageFeature(Hello{}, e); len(h.Features) != 0 {
			t.Errorf("%T announced %v", e, h.Features)
		}
	}
	e := &stepMessageEngine{}
	for _, bad := range []string{
		`{"factory":"f","job":2,"text":"hi"}`,
		`{"factory":"f","job":2,"step":"write","text":"   "}`,
		`{"factory":"f","job":2,"step":"write","text":"` + strings.Repeat("a", MaxStepMessageBytes+1) + `"}`,
	} {
		if _, err := m.call(e, json.RawMessage(bad)); wireCode(t, err) != CodeBadParams || len(e.got) != 0 {
			t.Fatalf("%.80s: %v", bad, err)
		}
	}
	if _, err := m.call(e, json.RawMessage(params)); err != nil {
		t.Fatal(err)
	}
	if len(e.got) != 1 || e.got[0].Step != "write" || e.got[0].Text != "use the new loader" {
		t.Fatalf("handed %+v", e.got)
	}
	if h := withFactoryJobStepMessageFeature(Hello{}, e); len(h.Features) != 1 || h.Features[0] != FeatureFactoryJobStepMessage {
		t.Fatalf("announced %v", h.Features)
	}
}
