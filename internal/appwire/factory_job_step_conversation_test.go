package appwire

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

type stepConversationEngine struct {
	factoryEngine
	got []FactoryJobStepConversationParams
}

func (s *stepConversationEngine) FactoryJobStepConversation(_ context.Context, p FactoryJobStepConversationParams) (FactoryJobStepConversation, error) {
	s.got = append(s.got, p)
	return FactoryJobStepConversation{Factory: p.Factory, Job: p.Job, Step: p.Step, Round: 2, Rounds: []int{1, 2}, Entries: []factory.StepEntry{{Role: "agent", Text: "Fixed."}}}, nil
}

// A STEP'S KEPT CONVERSATION IS ON THE APP WIRE: factory.job_step_conversation
// names a job's step, and optionally a round and a cursor; an engine that does
// not serve it neither registers it as served nor announces it.
func TestJobStepConversationIsRegisteredAnnouncedAndChecked(t *testing.T) {
	const name = "factory.job_step_conversation"
	m, ok := methods[name]
	if !ok {
		t.Fatalf("%s is not registered", name)
	}
	params := `{"factory":"f","job":2,"step":" write ","round":2,"cursor":100}`
	for _, e := range []Engine{&fakeEngine{}, &factoryEngine{}} {
		if _, err := m.call(e, json.RawMessage(params)); wireCode(t, err) != CodeUnknownMethod {
			t.Errorf("%T: %v", e, err)
		}
		if h := withFactoryJobStepConversationFeature(Hello{}, e); len(h.Features) != 0 {
			t.Errorf("%T announced %v", e, h.Features)
		}
	}
	e := &stepConversationEngine{}
	for _, bad := range []string{
		`{"factory":"f","job":2}`,
		`{"factory":"f","job":0,"step":"write"}`,
		`{"factory":"f","job":2,"step":"write","round":-1}`,
		`{"factory":"f","job":2,"step":"write","cursor":-1}`,
	} {
		if _, err := m.call(e, json.RawMessage(bad)); wireCode(t, err) != CodeBadParams || len(e.got) != 0 {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	if _, err := m.call(e, json.RawMessage(params)); err != nil {
		t.Fatal(err)
	}
	if len(e.got) != 1 || e.got[0].Step != "write" || e.got[0].Round != 2 || e.got[0].Cursor != 100 {
		t.Fatalf("handed %+v", e.got)
	}
	if h := withFactoryJobStepConversationFeature(Hello{}, e); len(h.Features) != 1 || h.Features[0] != FeatureFactoryJobStepConversation {
		t.Fatalf("announced %v", h.Features)
	}
}
