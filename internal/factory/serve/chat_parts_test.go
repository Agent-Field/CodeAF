package serve

import (
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A CHAT ROW NAMES THE MODEL EACH OF ITS PARTS USES: "answer" is what its
// turns run on (the chat's model, else the server's), "planning" what a
// planning quote prices and runs on (the chat's model, else the person's
// planning model). A part with no model is left out.
func TestAChatRowNamesEachPartsModel(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	o.h.config.AfiBriefModel = func() string { return "vendor/server" }
	var space api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &space)
	sp := "/v1/workstreams/" + space.Workstream.ID

	var picked, plain api.AgentChat
	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{Title: "Picked", Model: "deepseek/deepseek-v4.1-flash"}, 201, &picked)
	o.do(t, "santosh", "POST", sp+"/chats", -1, api.AgentChatNew{Title: "Plain"}, 201, &plain)
	rows := func() map[string][]api.AgentChatPart {
		var list api.AgentChatList
		o.do(t, "santosh", "GET", sp+"/chats", -1, nil, 200, &list)
		out := map[string][]api.AgentChatPart{}
		for _, c := range list.Chats {
			out[c.ID] = c.Parts
		}
		return out
	}
	got := rows()
	want := []api.AgentChatPart{{Part: api.ChatPartAnswer, Model: "deepseek/deepseek-v4.1-flash"}, {Part: api.ChatPartPlanning, Model: "deepseek/deepseek-v4.1-flash"}}
	if !slices.Equal(got[picked.ID], want) {
		t.Fatalf("picked parts = %+v", got[picked.ID])
	}
	if want := []api.AgentChatPart{{Part: api.ChatPartAnswer, Model: "vendor/server"}}; !slices.Equal(got[plain.ID], want) {
		t.Fatalf("plain parts = %+v", got[plain.ID])
	}

	o.do(t, "santosh", "PUT", sp+"/agent/preferences", 0, api.AfiPreferencesSet{PlanningModel: "fixture/planning"}, 200, nil)
	got = rows()
	if want := []api.AgentChatPart{{Part: api.ChatPartAnswer, Model: "vendor/server"}, {Part: api.ChatPartPlanning, Model: "fixture/planning"}}; !slices.Equal(got[plain.ID], want) {
		t.Fatalf("plain parts with a planning model = %+v", got[plain.ID])
	}
}
