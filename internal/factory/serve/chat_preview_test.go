package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestWorkChatPreviewOnlyShowsOwnActiveTurn(t *testing.T) {
	o := newWSOrg(t)
	o.driverMode(t, spaceRunner(0, new([]AgentTurn)))
	project := o.create(t, "santosh", api.WorkstreamNew{Name: "Project"})
	path := "/v1/workstreams/" + project.ID
	share := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &share, Rev: &project.Rev}, 200, nil)
	var chat api.AgentChat
	o.do(t, "santosh", "POST", path+"/chats", -1, nil, 201, &chat)
	o.do(t, "santosh", "POST", "/v1/resources/chat/"+chat.ID+"/grants", -1, personGrant("abir", "view"), 201, nil)
	seat := agentSeat{project.ID, "santosh", chat.ID}
	o.h.addAgentEntry(seat, api.AgentEntry{Turn: "older", Kind: api.AgentEntryAgent, Text: "Older answer"})
	o.h.addAgentEntry(seat, api.AgentEntry{Turn: "current", Kind: api.AgentEntryStep, Tool: "read_file", Text: "Private tool output"})
	o.h.agentDesk.mu.Lock()
	o.h.agentOfLocked(seat).state = api.AgentState{State: api.AgentWorking, Turn: "current"}
	o.h.agentDesk.mu.Unlock()

	var mine struct {
		Chats []struct {
			LiveTool string `json:"live_tool"`
		} `json:"chats"`
	}
	o.do(t, "santosh", "GET", path+"/chats", -1, nil, 200, &mine)
	if len(mine.Chats) != 1 || mine.Chats[0].LiveTool != "read_file" {
		t.Fatalf("own active chat = %+v", mine.Chats)
	}
	var shared struct {
		Others []map[string]any `json:"others"`
	}
	o.do(t, "abir", "GET", path+"/chats", -1, nil, 200, &shared)
	if len(shared.Others) != 1 || shared.Others[0]["live_tool"] != nil {
		t.Fatalf("shared chat = %+v", shared.Others)
	}
	o.h.agentDesk.mu.Lock()
	o.h.agentOfLocked(seat).state = api.AgentState{State: api.AgentIdle}
	o.h.agentDesk.mu.Unlock()
	mine.Chats = nil
	o.do(t, "santosh", "GET", path+"/chats", -1, nil, 200, &mine)
	if len(mine.Chats) != 1 || mine.Chats[0].LiveTool != "" {
		t.Fatalf("own idle chat = %+v", mine.Chats)
	}
}
