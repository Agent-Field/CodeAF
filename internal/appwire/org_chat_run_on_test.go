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

// OrgWorkstreamSpendRequest is the one spend post an engine sends: the
// chat named, the key sent as Idempotency-Key, and nothing that is not a spend.
func TestOrgWorkstreamSpendRequestNamesItsChatAndKey(t *testing.T) {
	req, err := OrgWorkstreamSpendRequest(OrgWorkstreamSpendParams{ID: "ws_a", USD: 0.02, Chat: "ch_a", Key: "tok-1"})
	if err != nil || req.Path != "/v1/workstreams/ws_a/spend" || req.IdempotencyKey != "tok-1" {
		t.Fatalf("req = %+v, %v", req, err)
	}
	if raw, _ := json.Marshal(req.Body); string(raw) != `{"usd":0.02,"chat":"ch_a"}` {
		t.Fatalf("body = %s", raw)
	}
	if _, err := OrgWorkstreamSpendRequest(OrgWorkstreamSpendParams{ID: "ws_a", USD: 0.02}); err == nil {
		t.Fatal("a spend with no key was built")
	}
	if got := withBigWork3Features(Hello{}, &orgSpaceEngine{}); slices.Contains(got.Features, FeatureOrgChatLocalTurns) {
		t.Fatalf("an engine that cannot run turns said %s", FeatureOrgChatLocalTurns)
	}
}

// factory.org_chat_state_set carries a runner chat's working state to the
// server, and refuses any other state before calling it.
func TestOrgChatStateSetCarriesTheState(t *testing.T) {
	e := &orgChatModelEngine{}
	if _, err := methods["factory.org_chat_state_set"].call(e, json.RawMessage(`{"connection":"c1","id":"ws_a","chat":"ch_abcdefghijklmnopqrstuvwxyz","state":"working"}`)); err != nil {
		t.Fatal(err)
	}
	if e.req.Method != "POST" || e.req.Path != "/v1/workstreams/ws_a/chats/ch_abcdefghijklmnopqrstuvwxyz/state" {
		t.Fatalf("req = %+v", e.req)
	}
	if raw, _ := json.Marshal(e.req.Body); string(raw) != `{"state":"working"}` {
		t.Fatalf("body = %s", raw)
	}
	for _, bad := range []string{`"state":"stopping"`, `"state":"idle","chat":""`} {
		if _, err := methods["factory.org_chat_state_set"].call(&orgChatModelEngine{}, json.RawMessage(`{"connection":"c1","id":"ws_a","chat":"ch_abcdefghijklmnopqrstuvwxyz",`+bad+`}`)); err == nil {
			t.Fatalf("%s was sent", bad)
		}
	}
	if got := withBigWork3Features(Hello{}, &orgSpaceEngine{}); !slices.Contains(got.Features, FeatureOrgChatRunOnState) {
		t.Fatalf("hello lacks %s", FeatureOrgChatRunOnState)
	}
}
