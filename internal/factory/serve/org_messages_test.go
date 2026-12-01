package serve

import (
	"encoding/json"
	"testing"
)

func TestOrgDirectMessagesArePrivateAndRevisioned(t *testing.T) {
	o := newWSOrg(t)
	path := "/v1/messages/direct/mia"
	body := json.RawMessage(`{"text":"Can you review this?"}`)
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
