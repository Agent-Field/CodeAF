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
