package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A job a routing rule sent to a team carries where it went, so a surface
// can link "Sent to <team> requests" to that workstream's task.
func TestJobCarriesTeamRequest(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	it := factory.Item{ID: 7, Repo: "acme/api", Num: 3, Kind: factory.KindIssue, State: factory.StateQueued,
		TeamRequest: &factory.TeamRequested{Team: "platform", WS: "ws-1", Task: "t-9", At: at}}
	raw, _ := json.Marshal(FromItem(it))
	if !strings.Contains(string(raw), `"team_request":{"team":"platform","ws":"ws-1","task":"t-9","at":"2026-12-01T09:00:00Z"}`) {
		t.Fatalf("job = %s", raw)
	}
	it.TeamRequest = nil
	raw, _ = json.Marshal(FromItem(it))
	if strings.Contains(string(raw), "team_request") {
		t.Fatalf("unrouted job carries team_request: %s", raw)
	}
}
