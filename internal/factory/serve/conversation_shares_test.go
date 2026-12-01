package serve

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestConversationShareIsOwnerCreatedAndReadOnly(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0, &turns))
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Roadmap"}).ID
	chat := contractChat(t, o, ws, "")
	base := "/v1/resources/chat/" + chat.ID
	msg := "/v1/workstreams/" + ws + "/agent/messages"
	o.do(t, "santosh", "POST", msg, -1, api.AgentMessageNew{Chat: chat.ID, Text: "A line to share"}, 202, nil)
	o.settle()
	body := map[string]string{"recipient": "abir"}
	o.do(t, "abir", "POST", base+"/conversation-shares", -1, body, 404, nil)
	var share api.ConversationShare
	o.do(t, "santosh", "POST", base+"/conversation-shares", -1, body, 201, &share)
	if share.Owner != "santosh" || share.Recipient != "abir" {
		t.Fatalf("share ACL = %+v", share)
	}
	copyPath := "/v1/conversation-shares/" + share.ID
	o.do(t, "santosh", "POST", msg, -1, api.AgentMessageNew{Chat: chat.ID, Text: "A later private line"}, 202, nil)
	o.settle()
	var copy api.ConversationShareView
	o.do(t, "abir", "GET", copyPath, -1, nil, 200, &copy)
	if len(copy.Entries) != 2 || copy.Entries[0].Text != "A line to share" {
		t.Fatalf("share should contain the original user and agent lines: %+v", copy)
	}
	o.do(t, "mia", "GET", copyPath, -1, nil, 404, nil)
	o.do(t, "abir", "GET", base+"/transcript", -1, nil, 404, nil)
	o.do(t, "abir", "POST", msg, -1, api.AgentMessageNew{Chat: chat.ID, Text: "Try to write"}, 404, nil)
	o.do(t, "abir", "DELETE", copyPath, -1, nil, 404, nil)
	o.do(t, "santosh", "DELETE", copyPath, -1, nil, 204, nil)
	o.do(t, "abir", "GET", copyPath, -1, nil, 404, nil)
}

// The pane has a registered session ID rather than a named chat ID.
func TestAfiPaneCanBeSharedByItsOwner(t *testing.T) {
	o := newWSOrg(t)
	var turns []AgentTurn
	o.serverMode(t, spaceRunner(0, &turns))
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Project notes"}).ID
	msg := "/v1/workstreams/" + ws + "/agent/messages"
	o.do(t, "santosh", "POST", msg, -1, api.AgentMessageNew{Text: "The current plan"}, 202, nil)
	o.settle()
	var share api.ConversationShare
	o.do(t, "santosh", "POST", "/v1/resources/session/"+store.AfiSessionID(ws, "santosh")+"/conversation-shares", -1,
		api.ConversationShareNew{Recipient: "abir"}, 201, &share)
	var copy api.ConversationShareView
	o.do(t, "abir", "GET", "/v1/conversation-shares/"+share.ID, -1, nil, 200, &copy)
	if len(copy.Entries) != 2 || copy.Entries[0].Text != "The current plan" {
		t.Fatalf("Afi copy = %+v", copy)
	}
}

func TestLocalConversationCopyBelongsToAuthenticatedUploader(t *testing.T) {
	o := newWSOrg(t)
	const uploads = "/v1/conversation-shares/local"
	entries := []api.SharedConversationLine{{At: "2026-11-29T17:00:00Z", Kind: "person", Text: "The launch is Tuesday."}}
	var share api.ConversationShare
	o.do(t, "santosh", "POST", uploads, -1, map[string]any{
		"recipient": "abir", "title": "Afi", "entries": entries,
	}, 201, &share)
	if share.Owner != "santosh" || share.Recipient != "abir" {
		t.Fatalf("share owner or recipient: %+v", share)
	}
	path := "/v1/conversation-shares/" + share.ID
	var copy api.ConversationShareView
	o.do(t, "abir", "GET", path, -1, nil, 200, &copy)
	if len(copy.Entries) != 1 || copy.Entries[0] != entries[0] {
		t.Fatalf("copy = %+v", copy)
	}
	o.do(t, "mia", "GET", path, -1, nil, 404, nil)
	o.do(t, "abir", "DELETE", path, -1, nil, 404, nil)
	o.do(t, "santosh", "DELETE", path, -1, nil, 204, nil)
	o.do(t, "abir", "GET", path, -1, nil, 404, nil)
}

func TestConversationShareListIsOwnerOnlyAndKeepsRevocation(t *testing.T) {
	o := newWSOrg(t)
	const path = "/v1/conversation-shares"
	upload := func(owner, recipient, title string) api.ConversationShare {
		t.Helper()
		var share api.ConversationShare
		o.do(t, owner, "POST", path+"/local", -1, api.LocalConversationShareNew{
			Recipient: recipient, Title: title,
			Entries: []api.SharedConversationLine{{Kind: "person", Text: "private snapshot body"}},
		}, 201, &share)
		return share
	}
	first := upload("santosh", "abir", "First")
	second := upload("santosh", "abir", "Second")
	theirs := upload("abir", "santosh", "From a colleague")
	o.do(t, "santosh", "DELETE", path+"/"+first.ID, -1, nil, 204, nil)
	o.do(t, "santosh", "GET", path+"/"+first.ID, -1, nil, 404, nil)

	type metadata struct {
		ID        string `json:"id"`
		RevokedAt string `json:"revoked_at"`
	}
	type page struct {
		Shares     []metadata `json:"shares"`
		NextCursor string     `json:"next_cursor"`
	}
	var a, b page
	var raw json.RawMessage
	o.do(t, "santosh", "GET", path+"?limit=1", -1, nil, 200, &raw)
	if strings.Contains(string(raw), "private snapshot body") {
		t.Fatal("share list exposed a snapshot")
	}
	if err := json.Unmarshal(raw, &a); err != nil || len(a.Shares) != 1 || a.NextCursor == "" {
		t.Fatalf("first page = %s, %v", raw, err)
	}
	o.do(t, "santosh", "GET", path+"?limit=1&cursor="+a.NextCursor, -1, nil, 200, &b)
	if len(b.Shares) != 1 || b.NextCursor != "" {
		t.Fatalf("second page = %+v", b)
	}
	seen := map[string]string{a.Shares[0].ID: a.Shares[0].RevokedAt, b.Shares[0].ID: b.Shares[0].RevokedAt}
	if seen[first.ID] == "" {
		t.Fatalf("revocation was lost: %+v", seen)
	}
	if revoked, found := seen[second.ID]; !found || revoked != "" {
		t.Fatalf("active copy is missing or revoked: %+v", seen)
	}
	var other page
	o.do(t, "abir", "GET", path, -1, nil, 200, &other)
	if len(other.Shares) != 1 || other.Shares[0].ID != theirs.ID {
		t.Fatalf("colleague list = %+v", other)
	}
}
