package serve

import (
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestTeamWorkReadsOnlyTeamProjectsBothPeopleMaySee(t *testing.T) {
	gone := time.Now()
	all := factory.OrgWorkstreams{
		"ws_owned":    {ID: "ws_owned", Owner: factory.WorkstreamOwner{Kind: "team", ID: "tm_a"}},
		"ws_shared":   {ID: "ws_shared", Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: []factory.Share{{Kind: "team", ID: "tm_a", Role: factory.RoleView}}},
		"ws_other":    {ID: "ws_other", Owner: factory.WorkstreamOwner{Kind: "team", ID: "tm_b"}},
		"ws_hidden":   {ID: "ws_hidden", Owner: factory.WorkstreamOwner{Kind: "team", ID: "tm_a"}},
		"ws_private":  {ID: "ws_private", Owner: factory.WorkstreamOwner{Kind: "team", ID: "tm_a"}, Private: true},
		"ws_archived": {ID: "ws_archived", Owner: factory.WorkstreamOwner{Kind: "team", ID: "tm_a"}, ArchivedAt: &gone},
		"ws_space":    {ID: "ws_space", Owner: factory.WorkstreamOwner{Kind: "team", ID: "tm_a"}, Space: true},
	}
	maker := func(ws factory.OrgWorkstream) bool { return ws.ID != "ws_hidden" }
	starter := func(factory.OrgWorkstream) bool { return true }
	got := teamWorkIDs(all, "tm_a", maker, starter)
	if want := []string{"ws_owned", "ws_shared"}; !slices.Equal(got, want) {
		t.Fatalf("team work read %v, want %v", got, want)
	}
	starterBlind := func(ws factory.OrgWorkstream) bool { return ws.ID != "ws_shared" }
	if got := teamWorkIDs(all, "tm_a", maker, starterBlind); !slices.Equal(got, []string{"ws_owned"}) {
		t.Fatalf("a project the starter cannot see was read: %v", got)
	}
	if got := teamWorkIDs(all, "", maker, starter); len(got) != 0 {
		t.Fatalf("no team read %v", got)
	}
}

func TestTeamWorkUnavailableOutsideTeamOrderRuns(t *testing.T) {
	d := &agentDoor{id: "ws_x", asker: "santosh"}
	if d.TeamWorkAvailable() {
		t.Fatal("an ordinary run offered team work")
	}
	if _, err := d.TeamWork(t.Context()); err == nil {
		t.Fatal("an ordinary run read team work")
	}
}
