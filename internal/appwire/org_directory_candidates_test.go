package appwire

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

type candidateEngine struct {
	factoryEngine
	directory *api.People
	members   []string
}

func (e *candidateEngine) FactoryOrgCall(_ context.Context, connection string, req OrgRequest, out any) error {
	if connection != "c1" {
		return Errorf(CodeForbidden, "wrong organization")
	}
	switch dst := out.(type) {
	case *api.People:
		if e.directory != nil {
			*dst = *e.directory
			return nil
		}
		return json.Unmarshal([]byte(`{"people":[{"handle":"mia","name":"Mia","role":"member"},{"handle":"mike","role":"member"},{"handle":"mila","name":"Mila","status":"invited"},{"handle":"milo","name":"Milo","role":"member","you":true}]}`), dst)
	case *OrgTeams:
		if e.members != nil {
			dst.Teams = []OrgTeam{{ID: "tm_large", Members: e.members}}
			return nil
		}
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

func TestTeamSuggestionsExcludeFiftyExistingMembersBeforeLimiting(t *testing.T) {
	directory := &api.People{People: []api.Person{{Handle: "zoe", Role: "member"}, {Handle: "yuri", Role: "member"}}}
	e := &candidateEngine{directory: directory}
	for i := range 50 {
		handle := fmt.Sprintf("member%02d", i)
		e.members = append(e.members, handle)
		directory.People = append(directory.People, api.Person{Handle: handle, Role: "member"})
	}
	for _, truncated := range []bool{false, true} {
		directory.Truncated = truncated
		out, err := Call(e, "org.teams.teammates", json.RawMessage(`{"connection":"c1","team":"tm_large"}`))
		if err != nil {
			t.Fatal(err)
		}
		got := out.(*directoryCandidates)
		want := []directoryCandidate{{Handle: "yuri"}, {Handle: "zoe"}}
		if !slices.Equal(got.People, want) || got.Truncated != truncated {
			t.Fatalf("directory truncated %t: got %+v, want %v and the same truncation flag", truncated, got, want)
		}
	}
}
