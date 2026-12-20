package serve

import (
	"os"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestDeleteOwnChat(t *testing.T) {
	o := newWSOrg(t)
	o.driverMode(t, spaceRunner(0, new([]AgentTurn)))
	project := o.create(t, "owner", api.WorkstreamNew{Name: "Project"})
	path := "/v1/workstreams/" + project.ID + "/chats"
	var chat, keep api.AgentChat
	o.do(t, "owner", "POST", path, -1, nil, 201, &chat)
	o.do(t, "owner", "POST", path, -1, nil, 201, &keep)
	target := path + "/" + chat.ID + "/delete"
	seat := agentSeat{project.ID, "owner", chat.ID}
	checkActions := func(eligible bool) {
		t.Helper()
		var list api.AgentChatList
		o.do(t, "owner", "GET", path, -1, nil, 200, &list)
		if len(list.Chats) != 2 {
			t.Fatalf("expected a pair of chats, got %d", len(list.Chats))
		}
		for _, c := range list.Chats {
			if c.Actions == nil || c.Actions.Delete != (c.ID == keep.ID || eligible) {
				t.Fatalf("unexpected deletion eligibility for %s: %+v", c.ID, c.Actions)
			}
		}
	}
	checkActions(true)
	dir := o.h.agentDir(seat)
	meta, ok := readChatMeta(dir)
	if !ok {
		t.Fatal("missing chat metadata")
	}
	meta.Place = "external:source"
	if err := writeChatMeta(dir, meta); err != nil {
		t.Fatal(err)
	}
	checkActions(false)
	meta.Place = ""
	if err := writeChatMeta(dir, meta); err != nil {
		t.Fatal(err)
	}
	confirm := map[string]bool{"confirm": true}
	o.do(t, "owner", "POST", target, -1, map[string]bool{"confirm": false}, 422, nil)
	for other := range o.tokens {
		if other != "owner" {
			o.do(t, other, "POST", target, -1, confirm, 404, nil)
			break
		}
	}
	o.h.agentDesk.mu.Lock()
	a := o.h.agentOfLocked(seat)
	a.state.State = api.AgentWorking
	o.h.agentDesk.mu.Unlock()
	checkActions(false)
	o.do(t, "owner", "POST", target, -1, confirm, 409, nil)
	o.h.agentDesk.mu.Lock()
	a.state.State = api.AgentIdle
	o.h.agentDesk.mu.Unlock()
	o.do(t, "owner", "POST", target, -1, confirm, 200, nil)
	o.do(t, "owner", "POST", target, -1, confirm, 404, nil)
	if _, err := os.Stat(o.h.agentDir(seat)); !os.IsNotExist(err) {
		t.Fatalf("chat directory still present: %v", err)
	}
	if _, found, err := o.st.Resource(chatKind, chat.ID); err != nil || found {
		t.Fatal("chat registration survived", err)
	}
	var list api.AgentChatList
	o.do(t, "owner", "GET", path, -1, nil, 200, &list)
	if len(list.Chats) != 1 || list.Chats[0].ID != keep.ID {
		t.Fatal("wrong chat removed")
	}
}
