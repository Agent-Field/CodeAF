package appwire

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type collaborationTeamEngine struct {
	suggestTeamEngine
}

func (e *collaborationTeamEngine) FactoryOrgCall(ctx context.Context, conn string, req OrgRequest, out any) error {
	switch dst := out.(type) {
	case *factory.Collaborations:
		e.routes = append(e.routes, req.Method+" "+req.Path)
		if strings.Contains(req.Path, "with_me=1") {
			return json.Unmarshal([]byte(`{"me":"santosh","pairs":[{"people":["abir","santosh"],"shared_threads":2,"shared_tickets":1,"last_at":"2026-11-20T09:00:00Z"}]}`), dst)
		}
		return json.Unmarshal([]byte(`{"pairs":[{"people":["abir","mia"],"shared_threads":3,"shared_tickets":0,"last_at":"2026-11-21T09:00:00Z"}]}`), dst)
	case *OrgTeams:
		e.routes = append(e.routes, req.Method+" "+req.Path)
		return json.Unmarshal([]byte(`{"teams":[{"id":"tm_new","name":"New","members":[]}]}`), dst)
	case *api.People:
		if strings.HasPrefix(req.Path, "/v1/searchref") {
			e.routes = append(e.routes, req.Method+" "+req.Path)
			return json.Unmarshal([]byte(`{"people":[{"handle":"santosh","you":true,"role":"member"},{"handle":"abir","role":"member"},{"handle":"zoe","role":"member"}]}`), dst)
		}
	}
	return e.suggestTeamEngine.FactoryOrgCall(ctx, conn, req, out)
}

// A DRAFT TEAM CARRIES THE COLLABORATION BETWEEN ITS PEOPLE, and an empty
// team's candidates carry theirs with the caller: both as the factory counted
// them over what the caller may read, never computed here.
func TestTeamSuggestionsAndTeammatesCarryCollaborationEvidence(t *testing.T) {
	e := &collaborationTeamEngine{}
	if !slices.Contains(helloFeatures(t, e), FeatureOrgTeamCollaboration) {
		t.Fatalf("hello is missing %q", FeatureOrgTeamCollaboration)
	}
	result, err := methods["org.teams.suggest"].call(e, []byte(`{"connection":"c1"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(result)
	if !strings.Contains(string(got), `"collaboration":[{"people":["abir","mia"],"shared_threads":3,"shared_tickets":0,"last_at":"2026-11-21T09:00:00Z"}]`) {
		t.Fatalf("suggestions = %s", got)
	}

	e.routes = nil
	result, err = methods["org.teams.teammates"].call(e, []byte(`{"connection":"c1","team":"tm_new"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, _ = json.Marshal(result)
	want := `{"people":[{"handle":"abir","evidence":{"shared_threads":2,"shared_tickets":1,"last_at":"2026-11-20T09:00:00Z"}},{"handle":"zoe"}]}`
	if string(got) != want {
		t.Fatalf("teammates = %s, want %s", got, want)
	}
	if !slices.Contains(e.routes, "GET /v1/searchref/people?exclude_team=tm_new") {
		t.Fatalf("the signed directory read did not request server-side membership exclusion: %v", e.routes)
	}
	if last := e.routes[len(e.routes)-1]; last != "GET /v1/searchref/collaboration?people=abir&people=zoe&with_me=1" {
		t.Fatalf("routes = %v", e.routes)
	}
}
