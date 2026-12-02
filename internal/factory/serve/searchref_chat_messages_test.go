package serve

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func seedChat(t *testing.T, o *wsOrg, ws, person, chat, title string, entries ...api.AgentEntry) {
	t.Helper()
	dir := o.h.chatDir(ws, person, chat)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := writeChatMeta(dir, chatMeta{Title: title, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, agentEntriesFile))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, e := range entries {
		line, _ := json.Marshal(e)
		f.Write(append(line, '\n'))
	}
}

// A search reads only the caller's own chats, anchors each hit by chat and
// seq, and matches without regard to case.
func TestOrgChatSearchReadsOnlyTheCallersChats(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Launch"})
	now := time.Now().UTC().Format(time.RFC3339Nano)
	seedChat(t, o, ws.ID, "santosh", "ch_"+"0123456789abcdefghijklmnop", "Mine",
		api.AgentEntry{Seq: 1, At: now, Kind: "person", By: "santosh", Text: "where is the Rollout plan"},
		api.AgentEntry{Seq: 2, At: now, Kind: "step", Text: "rollout step"})
	seedChat(t, o, ws.ID, "abir", "ch_"+"abcdefghijklmnop0123456789", "Theirs",
		api.AgentEntry{Seq: 1, At: now, Kind: "person", By: "abir", Text: "rollout secret"})
	var out api.OrgChatSearch
	o.do(t, "santosh", "GET", "/v1/searchref/workstreams/"+ws.ID+"/messages?q=rollout", -1, nil, 200, &out)
	if len(out.Hits) != 1 || out.Hits[0].Seq != 1 || out.Hits[0].Title != "Mine" || out.Hits[0].Excerpt == "" {
		t.Fatalf("hits = %+v", out.Hits)
	}
}
