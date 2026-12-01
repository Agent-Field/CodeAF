package serve

import (
	"encoding/json"
	"strconv"
	"testing"
)

func TestOrgDirectMessagesArePrivateAndRevisioned(t *testing.T) {
	o := newWSOrg(t)
	path := "/v1/messages/direct/mia"
	body := json.RawMessage(`{"text":"Can you review this?"}`)
	o.request(t, "GET", path, "operator-secret", nil, 403, nil)
	o.do(t, "santosh", "POST", path, -1, body, 428, nil)
	o.do(t, "santosh", "POST", "/v1/messages/direct/someone", 0, body, 404, nil)
	o.do(t, "santosh", "POST", path, 0, body, 201, nil)
	o.do(t, "santosh", "POST", path, 0, body, 409, nil)
	var thread struct {
		Revision int
		Messages []struct{ ID, Sender, Text string }
	}
	o.do(t, "mia", "GET", "/v1/messages/direct/santosh", -1, nil, 200, &thread)
	if thread.Revision != 1 || len(thread.Messages) != 1 || thread.Messages[0].ID == "" || thread.Messages[0].Sender != "santosh" || thread.Messages[0].Text != "Can you review this?" {
		t.Fatalf("recipient thread = %+v", thread)
	}
	o.do(t, "owner", "GET", path, -1, nil, 200, &thread)
	if thread.Revision != 0 || len(thread.Messages) != 0 {
		t.Fatalf("operator read someone else's messages: %+v", thread)
	}
}

func TestOrgMentionDeliveryFollowsCommittedVisibleMessage(t *testing.T) {
	o := newWSOrg(t)
	path := "/v1/messages/direct/mia"
	inbox := "/v1/messages/mentions"
	o.do(t, "santosh", "POST", path, 0, json.RawMessage(`{"text":"Hello","mentions":["abir"]}`), 403, nil)
	body := json.RawMessage(`{"text":"Hello","mentions":["mia","@MIA"]}`)
	var sent struct {
		Message struct {
			ID       string
			Mentions []string
		}
	}
	o.do(t, "santosh", "POST", path, 0, body, 201, &sent)
	o.do(t, "santosh", "POST", path, 0, body, 409, nil)
	if len(sent.Message.Mentions) != 1 || sent.Message.Mentions[0] != "mia" {
		t.Fatalf("committed typed mentions: %+v", sent)
	}
	o.do(t, "santosh", "POST", "/v1/messages/direct/abir", 0, json.RawMessage(`{"text":"For Abir","mentions":["abir"]}`), 201, nil)
	o.do(t, "santosh", "POST", path, 1, body, 201, nil)
	restartAccessOrg(t, o)
	var got struct {
		NextCursor    int `json:"next_cursor"`
		Notifications []struct {
			MessageID string `json:"message_id"`
			Sender    string
		}
	}
	o.do(t, "mia", "GET", inbox, -1, nil, 200, &got)
	if len(got.Notifications) != 2 || got.Notifications[0].MessageID != sent.Message.ID || got.Notifications[0].Sender != "santosh" {
		t.Fatalf("recipient notifications: %+v", got)
	}
	if got.NextCursor != 2 {
		t.Fatalf("recipient-only cursor = %d, want 2", got.NextCursor)
	}
	o.do(t, "mia", "GET", inbox+"?cursor="+strconv.Itoa(got.NextCursor), -1, nil, 200, &got)
	if len(got.Notifications) != 0 {
		t.Fatalf("notification repeated after its cursor: %+v", got)
	}
	o.do(t, "owner", "GET", inbox, -1, nil, 200, &got)
	if len(got.Notifications) != 0 {
		t.Fatalf("other member notifications: %+v", got)
	}
}
