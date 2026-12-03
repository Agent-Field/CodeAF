package serve

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A TEAM SAYS WHO MADE IT, WHAT IT IS AND WHO LEADS IT. Only an operator sets
// the description and lead, the lead is one of the team's members, and a
// lead who leaves the team stops leading it.
func TestTeamSaysWhoMadeItAndWhoLeadsIt(t *testing.T) {
	sc := newOrgRepoScene(t)
	var team api.Team
	if w := sc.do("POST", "/v1/teams", sc.santosh, map[string]string{"name": "Payments"}, ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &team) != nil || team.CreatedBy != "santosh" {
		t.Fatalf("team = %d %s", w.Code, w.Body)
	}
	about := api.TeamAbout{Description: "Payments, invoices and webhooks.", Lead: "abir"}
	if w := sc.do("PUT", "/v1/teams/"+team.ID+"/about", sc.santosh, about, ""); w.Code != 422 {
		t.Fatalf("a lead outside the team = %d %s", w.Code, w.Body)
	}
	if w := sc.do("PUT", "/v1/teams/"+team.ID+"/members/abir", sc.santosh, nil, ""); w.Code != 200 {
		t.Fatalf("member = %d %s", w.Code, w.Body)
	}
	if w := sc.do("PUT", "/v1/teams/"+team.ID+"/about", sc.abir, about, ""); w.Code != 403 {
		t.Fatalf("a member set the team's details = %d", w.Code)
	}
	if w := sc.do("PUT", "/v1/teams/"+team.ID+"/about", sc.santosh, about, ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &team) != nil ||
		team.Lead != "abir" || team.Description != about.Description {
		t.Fatalf("about = %d %s", w.Code, w.Body)
	}
	// A fresh value: an empty lead is left out of the reply, so decoding
	// over the old team would keep its lead.
	var left api.Team
	if w := sc.do("DELETE", "/v1/teams/"+team.ID+"/members/abir", sc.santosh, nil, ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &left) != nil || left.Lead != "" {
		t.Fatalf("the lead left and still leads: %d %s", w.Code, w.Body)
	}
}
