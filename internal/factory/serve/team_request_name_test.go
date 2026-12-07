package serve

import (
	"fmt"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A job a routing rule sent to a team names that team on the queue row and on
// the job's own read, so "Sent to Platform's requests" needs no second read.
// A team since deleted leaves the name absent, never a stale or made-up one.
func TestTeamRequestNamesItsTeam(t *testing.T) {
	f, _, _ := teamsFixture(t)
	const op = "operator-secret"
	var platform api.Team
	f.request(t, "POST", "/v1/teams", op, api.TeamName{Name: "Platform"}, 200, &platform)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	sent, err := f.st.Create(factory.Item{Title: "sent", Repo: "acme/api", Num: 7, URL: "https://github.com/acme/api/issues/7", Kind: factory.KindIssue, Origin: factory.OriginForge, State: factory.StateNew,
		TeamRequest: &factory.TeamRequested{Team: platform.ID, WS: "ws-1", Task: "tk-1", At: at}})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := f.st.Create(factory.Item{Title: "gone", Repo: "acme/api", Num: 8, URL: "https://github.com/acme/api/issues/8", Kind: factory.KindIssue, Origin: factory.OriginForge, State: factory.StateNew,
		TeamRequest: &factory.TeamRequested{Team: "tm_deleted", WS: "ws-2", Task: "tk-2", At: at}})
	if err != nil {
		t.Fatal(err)
	}
	var q api.Queue
	f.request(t, "GET", "/v1/queue", op, nil, 200, &q)
	rows := map[int]api.Job{}
	for _, j := range q.Jobs {
		rows[j.ID] = j
	}
	if tr := rows[sent.ID].TeamRequest; tr == nil || tr.Team != platform.ID || tr.TeamName != "Platform" {
		t.Fatalf("queue row team_request = %+v", tr)
	}
	if tr := rows[gone.ID].TeamRequest; tr == nil || tr.TeamName != "" {
		t.Fatalf("deleted team's row team_request = %+v", tr)
	}
	var job api.Job
	f.request(t, "GET", fmt.Sprintf("/v1/jobs/%d", sent.ID), op, nil, 200, &job)
	if tr := job.TeamRequest; tr == nil || tr.TeamName != "Platform" {
		t.Fatalf("job read team_request = %+v", tr)
	}
}
