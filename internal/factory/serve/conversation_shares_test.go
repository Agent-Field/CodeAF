package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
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
	o.do(t, "abir", "DELETE", copyPath, -1, nil, 404, nil)
	o.do(t, "santosh", "DELETE", copyPath, -1, nil, 204, nil)
	o.do(t, "abir", "GET", copyPath, -1, nil, 404, nil)
}
