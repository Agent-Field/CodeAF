package serve

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestWorkChatCountsScope(t *testing.T) {
	o := newWSOrg(t)
	o.driverMode(t, spaceRunner(0, new([]AgentTurn)))
	project := o.create(t, "santosh", api.WorkstreamNew{Name: "Project"})
	path := "/v1/workstreams/" + project.ID
	share := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &share, Rev: &project.Rev}, 200, nil)
	var chat api.AgentChat
	o.do(t, "santosh", "POST", path+"/chats", -1, nil, 201, &chat)
	o.do(t, "abir", "POST", path+"/chats", -1, nil, 201, nil)
	var space api.MySpace
	o.do(t, "santosh", "GET", "/v1/myspace", -1, nil, 200, &space)
	o.do(t, "santosh", "POST", "/v1/workstreams/"+space.Workstream.ID+"/chats", -1, nil, 201, nil)

	o.h.agentDesk.mu.Lock()
	o.h.agentOfLocked(agentSeat{project.ID, "santosh", chat.ID}).state.State = api.AgentWorking
	o.h.agentDesk.mu.Unlock()

	check := func(person string, total, running int) {
		t.Helper()
		var got map[string]int
		code, body := o.spaceCall(t, person, "GET", "/v1/workstreams/chat-counts")
		if code != 200 || json.Unmarshal([]byte(body), &got) != nil || len(got) != 2 || got["total"] != total || got["running"] != running {
			t.Fatalf("counts for %s = %d %s, want %d total and %d running", person, code, body, total, running)
		}
	}
	check("santosh", 2, 1)
	check("abir", 1, 0)
	check("owner", 0, 0)
	projects, err := o.h.config.Store.Workstreams()
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := spaceOf(projects, "abir"); exists {
		t.Fatal("the count read created a private space")
	}
	o.do(t, "santosh", "DELETE", path, -1, nil, 204, nil)
	check("santosh", 1, 0)
	check("abir", 0, 0)
}
