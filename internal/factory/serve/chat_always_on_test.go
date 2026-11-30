package serve

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestSwitchProjectChatAlwaysOnKeepsConversationPrivate(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Release"}).ID
	contractWorkstreamShares(t, o, ws, "abir", "edit")
	chat := contractChat(t, o, ws, "")
	keepContractEntry(t, filepath.Join(o.h.chatDir(ws, "santosh", chat.ID), "entries.jsonl"), api.AgentEntry{Seq: 1, By: "santosh", Text: "Private release notes"})
	base := "/v1/workstreams/" + ws
	path := base + "/chats/" + chat.ID + "/always-on"
	body := map[string]string{"name": "Release planner", "instructions": "Help plan this release."}
	o.do(t, "abir", "POST", path, -1, body, http.StatusNotFound, nil)
	var promoted, retried api.OrgAgent
	o.do(t, "santosh", "POST", path, -1, body, http.StatusCreated, &promoted)
	o.do(t, "santosh", "POST", path, -1, body, http.StatusOK, &retried)
	if promoted.ID == "" || promoted.ID != retried.ID || promoted.Name != "Release planner" {
		t.Fatalf("promoted=%+v retried=%+v", promoted, retried)
	}
	var own api.AgentChatList
	o.do(t, "santosh", "GET", base+"/chats", -1, nil, http.StatusOK, &own)
	if len(own.Chats) != 1 || !own.Chats[0].AlwaysOn || own.Chats[0].Agent == nil || own.Chats[0].Agent.ID != promoted.ID {
		t.Fatalf("chat after promotion = %+v", own)
	}
	var heard api.WorkstreamAgent
	o.do(t, "santosh", "GET", base+"/agent?chat="+chat.ID, -1, nil, http.StatusOK, &heard)
	if len(heard.Entries) != 1 || heard.Entries[0].Text != "Private release notes" {
		t.Fatalf("chat entries = %+v", heard.Entries)
	}
	o.do(t, "abir", "GET", base+"/agent?chat="+chat.ID, -1, nil, http.StatusNotFound, nil)
	var other api.OrgAgentList
	o.do(t, "abir", "GET", "/v1/agents", -1, nil, 200, &other)
	for _, a := range other.Agents {
		if a.ID == promoted.ID {
			t.Fatal("another editor can see the private agent")
		}
	}
}
