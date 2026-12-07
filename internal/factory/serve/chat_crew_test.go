package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestBringInHelpersMakesServerChatACrew(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Release"}).ID
	chat := contractChat(t, o, ws, "")
	base := "/v1/workstreams/" + ws
	path := base + "/chats/" + chat.ID + "/crew"
	body := map[string]string{"name": "Release crew", "instructions": "Help plan this release.", "helper": "Review the plan for missing acceptance criteria."}
	contractWorkstreamShares(t, o, ws, "abir", "edit")
	o.do(t, "abir", "POST", path, -1, body, http.StatusNotFound, nil)
	var crew api.OrgAgent
	o.do(t, "santosh", "POST", path, -1, body, http.StatusCreated, &crew)
	var roster api.WorkstreamAgentList
	o.do(t, "abir", "GET", base+"/agents", -1, nil, 200, &roster)
	if len(roster.Agents) != 1 || roster.Agents[0].Kind != "crew" || roster.Agents[0].ID != crew.ID {
		t.Fatalf("crew roster = %+v", roster)
	}
	var made api.WorkstreamTask
	o.do(t, "abir", "POST", base+"/tasks", -1, map[string]any{
		"title": "Draft release notes", "done_by": map[string]string{"kind": "crew", "crew_id": crew.ID},
	}, 201, &made)
	if made.DoneBy.Kind != "crew" || made.DoneBy.Name != crew.Name || made.Owner.ID != "abir" {
		t.Fatalf("task doer = %+v, owner = %+v", made.DoneBy, made.Owner)
	}
	o.do(t, "abir", "GET", base+"/agent?chat="+chat.ID, -1, nil, http.StatusNotFound, nil)
}
