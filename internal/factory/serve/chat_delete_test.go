package serve

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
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

// A CHAT IS DELETED ONCE ITS REGISTRATION IS (review of PR 3170): a folder
// that could not be removed after the registry let it go answered 500, and a
// retry then answered not found. It answers deleted, the chat is gone from the
// list, and the next start removes what was left.
func TestADeletedChatWhoseFolderStaysIsStillDeleted(t *testing.T) {
	o := newWSOrg(t)
	o.driverMode(t, spaceRunner(0, new([]AgentTurn)))
	project := o.create(t, "owner", api.WorkstreamNew{Name: "Project"})
	path := "/v1/workstreams/" + project.ID + "/chats"
	var chat api.AgentChat
	o.do(t, "owner", "POST", path, -1, nil, 201, &chat)
	removeChatFolder = func(string) error { return os.ErrPermission }
	t.Cleanup(func() { removeChatFolder = os.RemoveAll })
	o.do(t, "owner", "POST", path+"/"+chat.ID+"/delete", -1, map[string]bool{"confirm": true}, 200, nil)
	if _, found, err := o.st.Resource(chatKind, chat.ID); err != nil || found {
		t.Fatal("chat registration survived", err)
	}
	var list api.AgentChatList
	o.do(t, "owner", "GET", path, -1, nil, 200, &list)
	if len(list.Chats) != 0 {
		t.Fatalf("a deleted chat is listed: %+v", list.Chats)
	}
	chats := o.h.chatsDir(project.ID, "owner")
	if held := deletingFolders(t, chats); len(held) != 1 {
		t.Fatalf("held for deletion: %v", held)
	}
	removeChatFolder = os.RemoveAll
	o.h.sweepChatDeletions()
	if held := deletingFolders(t, chats); len(held) != 0 {
		t.Fatalf("the start left %v", held)
	}
}

// A START SETTLES A DELETION A STOP CUT SHORT (review of PR 3170): a chat
// held for deletion while still registered goes back to its folder and is
// listed again; one whose registration was removed is removed; anything else
// held there is left alone.
func TestAStartSettlesAChatDeletionCutShort(t *testing.T) {
	o := newWSOrg(t)
	o.driverMode(t, spaceRunner(0, new([]AgentTurn)))
	project := o.create(t, "owner", api.WorkstreamNew{Name: "Project"})
	path := "/v1/workstreams/" + project.ID + "/chats"
	var kept, gone api.AgentChat
	o.do(t, "owner", "POST", path, -1, nil, 201, &kept)
	o.do(t, "owner", "POST", path, -1, nil, 201, &gone)
	chats := o.h.chatsDir(project.ID, "owner")
	hold := func(name, id string) string {
		t.Helper()
		staging := filepath.Join(chats, chatDeletingPrefix+name)
		if err := os.MkdirAll(staging, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(chats, id), filepath.Join(staging, id)); err != nil {
			t.Fatal(err)
		}
		return staging
	}
	hold("1", kept.ID)
	hold("2", gone.ID)
	if err := o.st.WithResourceMove(func(move store.ResourceMove) error { return move.DeleteChat(gone.ID) }); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(chats, chatDeletingPrefix+"3", "notes")
	if err := os.MkdirAll(stray, 0o700); err != nil {
		t.Fatal(err)
	}
	var list api.AgentChatList
	o.do(t, "owner", "GET", path, -1, nil, 200, &list)
	if len(list.Chats) != 0 {
		t.Fatalf("held chats are listed: %+v", list.Chats)
	}
	o.h.sweepChatDeletions()
	o.do(t, "owner", "GET", path, -1, nil, 200, &list)
	if len(list.Chats) != 1 || list.Chats[0].ID != kept.ID {
		t.Fatalf("after the start the list is %+v", list.Chats)
	}
	if _, err := os.Stat(filepath.Join(chats, gone.ID)); !os.IsNotExist(err) {
		t.Fatalf("the deleted chat came back: %v", err)
	}
	if held := deletingFolders(t, chats); len(held) != 1 || held[0] != chatDeletingPrefix+"3" {
		t.Fatalf("after the start these are held: %v", held)
	}
	if _, err := os.Stat(stray); err != nil {
		t.Fatalf("an unknown folder was removed: %v", err)
	}
}

func deletingFolders(t *testing.T, chats string) []string {
	t.Helper()
	entries, err := os.ReadDir(chats)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), chatDeletingPrefix) {
			out = append(out, e.Name())
		}
	}
	return out
}

// THE LIST OFFERS DELETE ONLY WHERE THE ROUTE TAKES IT (review of PR 3170): a
// chat linked to a task or a place is refused 409 by the route, and its row
// offers no Delete; unlinked, it offers Delete and the route takes it.
func TestTheChatListOffersDeleteOnlyWhereTheRouteTakesIt(t *testing.T) {
	o := newWSOrg(t)
	o.driverMode(t, spaceRunner(0, new([]AgentTurn)))
	project := o.create(t, "owner", api.WorkstreamNew{Name: "Project"})
	path := "/v1/workstreams/" + project.ID + "/chats"
	var chat api.AgentChat
	o.do(t, "owner", "POST", path, -1, nil, 201, &chat)
	dir := o.h.agentDir(agentSeat{project.ID, "owner", chat.ID})
	offered := func() bool {
		t.Helper()
		var list api.AgentChatList
		o.do(t, "owner", "GET", path, -1, nil, 200, &list)
		if len(list.Chats) != 1 || list.Chats[0].Actions == nil {
			t.Fatalf("the list is %+v", list.Chats)
		}
		return list.Chats[0].Actions.Delete
	}
	confirm := map[string]bool{"confirm": true}
	for _, link := range []func(*chatMeta){func(m *chatMeta) { m.Task = "tk_linked" }, func(m *chatMeta) { m.Place = "external:source" }} {
		meta, ok := readChatMeta(dir)
		if !ok {
			t.Fatal("missing chat metadata")
		}
		link(&meta)
		if err := writeChatMeta(dir, meta); err != nil {
			t.Fatal(err)
		}
		if offered() {
			t.Fatalf("a linked chat (%+v) offers Delete", meta)
		}
		o.do(t, "owner", "POST", path+"/"+chat.ID+"/delete", -1, confirm, 409, nil)
		meta.Task, meta.Place = "", ""
		if err := writeChatMeta(dir, meta); err != nil {
			t.Fatal(err)
		}
	}
	if !offered() {
		t.Fatal("an unlinked chat offers no Delete")
	}
	o.do(t, "owner", "POST", path+"/"+chat.ID+"/delete", -1, confirm, 200, nil)
}
