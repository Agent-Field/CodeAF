package appwire

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type candidateEngine struct{ factoryEngine }

func (*candidateEngine) FactoryOrgCall(_ context.Context, connection string, req OrgRequest, out any) error {
	if connection != "c1" {
		return Errorf(CodeForbidden, "wrong organization")
	}
	switch dst := out.(type) {
	case *api.People:
		return json.Unmarshal([]byte(`{"people":[{"handle":"mia","name":"Mia","role":"member"},{"handle":"mike","role":"member"},{"handle":"mila","name":"Mila","status":"invited"},{"handle":"milo","name":"Milo","role":"member","you":true}]}`), dst)
	case *OrgTeams:
		return json.Unmarshal([]byte(`{"teams":[{"id":"tm_empty","members":[]},{"id":"tm_partial","members":["mia"]},{"id":"tm_full","members":["mia","mike","milo"]}]}`), dst)
	}
	return Errorf(CodeBadParams, "unexpected directory route")
}

func TestMentionCandidatesUseVisibleSignedInPeople(t *testing.T) {
	testDirectoryCandidates(t, "org.people.mention_candidates", `{"connection":"c1","query":"@mi","recipient":"mia"}`, `{"people":[{"handle":"mia","name":"Mia"}]}`)
}

func testDirectoryCandidates(t *testing.T, method, params, want string) {
	t.Helper()
	out, err := Call(&candidateEngine{}, method, json.RawMessage(params))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil || string(raw) != want {
		t.Fatalf("%s: got %s, %v, want %s", method, raw, err, want)
	}
}
func TestTeamSuggestionsExcludeExistingMembers(t *testing.T) {
	testDirectoryCandidates(t, "org.teams.teammates", `{"connection":"c1","team":"tm_empty"}`, `{"people":[{"handle":"mia","name":"Mia"},{"handle":"mike"}]}`)
	testDirectoryCandidates(t, "org.teams.teammates", `{"connection":"c1","team":"tm_partial"}`, `{"people":[{"handle":"mike"}]}`)
	testDirectoryCandidates(t, "org.teams.teammates", `{"connection":"c1","team":"tm_full"}`, `{"people":[]}`)
}
