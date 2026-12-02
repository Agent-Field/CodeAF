package appwire

import (
	"encoding/json"
	"net/http"
	"testing"
)

// A team's Recent is the organization's record for that team, as sent.
func TestOrgTeamActivityReadsTheTeamsRecord(t *testing.T) {
	e := &orgTaskActionEngine{}
	if _, err := methods["factory.org_team_activity"].call(e, json.RawMessage(`{"connection":"c","team":"tm_1"}`)); err != nil {
		t.Fatal(err)
	}
	if e.request.Method != http.MethodGet || e.request.Path != "/v1/activity?on=team%3Atm_1" {
		t.Fatalf("request %+v", e.request)
	}
}
