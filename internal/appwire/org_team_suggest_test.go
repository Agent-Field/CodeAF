package appwire

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type suggestTeamEngine struct {
	factoryEngine
	routes []string
}

func (e *suggestTeamEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, out any) error {
	e.routes = append(e.routes, req.Method+" "+req.Path)
	switch dst := out.(type) {
	case *OrgWorkstreams:
		return json.Unmarshal([]byte(`{"workstreams":[
			{"id":"ws_hidden","name":"Private","owner":{"kind":"person","id":"mia"},"my_role":"","shares":[{"kind":"person","id":"abir","role":"edit"}]},
			{"id":"ws_launch","name":"Launch","owner":{"kind":"person","id":"mia"},"my_role":"view","shares":[
				{"kind":"person","id":"abir","role":"edit"},{"kind":"person","id":"gone","role":"edit"},
				{"kind":"person","id":"zoe","role":"view"},{"kind":"team","id":"tm_all","role":"full"}
			]}
		]}`), dst)
	case *api.People:
		return json.Unmarshal([]byte(`{"people":[{"handle":"mia"},{"handle":"abir"},{"handle":"zoe"}]}`), dst)
	}
	return nil
}

func TestTeamSuggestionUsesReadableProjectsAndCurrentEditors(t *testing.T) {
	e := &suggestTeamEngine{}
	if !slices.Contains(helloFeatures(t, e), FeatureOrgTeamSuggest) {
		t.Fatal("team suggestions feature is missing")
	}
	m, ok := methods["org.teams.suggest"]
	if !ok {
		t.Fatal("org.teams.suggest is missing")
	}
	result, err := m.call(e, []byte(`{"connection":"c1"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"suggestions":[{"name":"Launch","people":["abir","mia"],"projects":["ws_launch"],"evidence":[{"project":"ws_launch","person":"abir","role":"edit"},{"project":"ws_launch","person":"mia","role":"owner"}]}]}`
	if string(got) != want {
		t.Fatalf("suggestions = %s, want %s", got, want)
	}
	if !reflect.DeepEqual(e.routes, []string{"GET /v1/workstreams", "GET /v1/people", "GET /v1/collaboration?people=abir&people=mia"}) {
		t.Fatalf("routes = %v", e.routes)
	}
}
