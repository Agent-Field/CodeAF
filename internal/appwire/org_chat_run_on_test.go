package appwire

import (
	"encoding/json"
	"slices"
	"testing"
)

// factory.org_workstream_chat_new carries run_on (where the chat runs) to the
// server, and refuses a value that is neither "server" nor "runner:<id>".
func TestOrgChatNewCarriesWhereItRuns(t *testing.T) {
	e := &orgChatModelEngine{}
	_, err := methods["factory.org_workstream_chat_new"].call(e, json.RawMessage(`{"connection":"c1","id":"ws_a","run_on":" runner:mbp "}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := e.req.Body.(map[string]string)
	if body["run_on"] != "runner:mbp" {
		t.Fatalf("body = %#v", e.req.Body)
	}
	for _, bad := range []string{`"laptop"`, `"runner:"`, `"runner:two words"`} {
		if _, err := methods["factory.org_workstream_chat_new"].call(e, json.RawMessage(`{"connection":"c1","id":"ws_a","run_on":`+bad+`}`)); err == nil {
			t.Fatalf("run_on %s was sent", bad)
		}
	}
	if got := withBigWork3Features(Hello{}, &orgSpaceEngine{}); !slices.Contains(got.Features, FeatureOrgChatRunOn) {
		t.Fatalf("hello lacks %s", FeatureOrgChatRunOn)
	}
}

// An organization engine says its chat rows name each part's model.
func TestHelloSaysChatRowsNameTheirParts(t *testing.T) {
	if got := withBigWork3Features(Hello{}, &orgSpaceEngine{}); !slices.Contains(got.Features, FeatureOrgChatParts) {
		t.Fatalf("hello lacks %s", FeatureOrgChatParts)
	}
}

// factory.org_workstream_agent carries local_cannot through, and an
// organization engine says so.
func TestOrgAgentCarriesARunnerChatsLocalCaps(t *testing.T) {
	var a OrgWorkstreamAgent
	if err := json.Unmarshal([]byte(`{"id":"ws_a","cannot":"x","local_cannot":""}`), &a); err != nil || a.LocalCannot == nil || *a.LocalCannot != "" {
		t.Fatalf("agent = %+v, %v", a, err)
	}
	if got := withBigWork3Features(Hello{}, &orgSpaceEngine{}); !slices.Contains(got.Features, FeatureOrgChatRunOnCaps) {
		t.Fatalf("hello lacks %s", FeatureOrgChatRunOnCaps)
	}
}
