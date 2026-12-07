package appwire

import (
	"encoding/json"
	"testing"
)

type crewsCountEngine struct {
	fakeEngine
	crews []Crew
}

func (e *crewsCountEngine) ListCrews() ([]Crew, error) { return e.crews, nil }

// THE CREWS LIST SAYS HOW MANY AGENTS ITS CREWS HOLD, each counted once even
// when it is in several crews, so the desk can say "4 teams · 11 agents".
func TestCrewsListCountsEachAgentOnce(t *testing.T) {
	e := &crewsCountEngine{crews: []Crew{
		{ID: "c1", Members: []CrewMember{{Agent: "a"}, {Agent: "b"}}},
		{ID: "c2", Members: []CrewMember{{Agent: "b"}, {Agent: "c"}}, FormerMembers: []CrewMember{{Agent: "d"}}},
		{ID: "c3"},
	}}
	got, err := methods["crews.list"].call(e, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got)
	var out struct {
		Crews  []Crew `json:"crews"`
		Agents *int   `json:"agents"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Crews) != 3 || out.Agents == nil || *out.Agents != 3 {
		t.Fatalf("crews.list = %s %v, want 3 crews and 3 agents", raw, err)
	}
}
