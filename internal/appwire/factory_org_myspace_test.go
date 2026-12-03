package appwire

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
)

type orgSpaceEngine struct{ factoryEngine }

func (*orgSpaceEngine) FactoryOrgCall(_ context.Context, _ string, _ OrgRequest, out any) error {
	return json.Unmarshal([]byte(`{"id":"ws_space","name":"My space","space":true}`), out)
}

func TestOrgWorkstreamReadPreservesMySpace(t *testing.T) {
	reply, err := methods["factory.org_workstream"].call(&orgSpaceEngine{}, json.RawMessage(`{"connection":"c1","id":"ws_space"}`))
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Space bool `json:"space"`
	}
	if err := json.Unmarshal(wire, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Space {
		t.Fatalf("workstream reply lost the server's My space flag: %s", wire)
	}
}

type orgChatNewEngine struct {
	factoryEngine
	sent OrgRequest
}

func (e *orgChatNewEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, out any) error {
	e.sent = req
	return json.Unmarshal([]byte(`{"id":"ch_01J00000000000000000000000","title":"t","state":"idle"}`), out)
}

func TestOrgWorkstreamChatNewCarriesChosenSkills(t *testing.T) {
	for _, c := range []struct{ params, body string }{
		{`{"connection":"c1","id":"ws_1","skills":["lint","review"]}`, `{"skills":["lint","review"]}`},
		{`{"connection":"c1","id":"ws_1","skills":[]}`, `{"skills":[]}`},
		{`{"connection":"c1","id":"ws_1"}`, `{}`},
	} {
		e := &orgChatNewEngine{}
		if _, err := methods["factory.org_workstream_chat_new"].call(e, json.RawMessage(c.params)); err != nil {
			t.Fatalf("%s: %v", c.params, err)
		}
		if got, _ := json.Marshal(e.sent.Body); string(got) != c.body {
			t.Fatalf("%s sent %s, want %s", c.params, got, c.body)
		}
	}
	for _, bad := range []string{`{"connection":"c1","id":"ws_1","skills":["a/b"]}`, `{"connection":"c1","id":"ws_1","skills":[""]}`} {
		if _, err := methods["factory.org_workstream_chat_new"].call(&orgChatNewEngine{}, json.RawMessage(bad)); err == nil {
			t.Fatalf("%s was accepted", bad)
		}
	}
	if got := withFactoryOrgMySpaceFeature(Hello{}, &orgSpaceEngine{}); !slices.Contains(got.Features, FeatureOrgChatNewSkills) {
		t.Fatalf("hello lacks %s: %v", FeatureOrgChatNewSkills, got.Features)
	}
}

func TestOrgChatPayerAsksOneSafeQuery(t *testing.T) {
	const hs = "hs_0123456789abcdef01234567"
	for _, c := range []struct{ params, path string }{
		{`{"connection":"c1"}`, "/v1/me/chat-payer"},
		{`{"connection":"c1","project":"ws_1","chat":"ch_01J00000000000000000000000"}`, "/v1/me/chat-payer?chat=ch_01J00000000000000000000000&project=ws_1"},
		{`{"connection":"c1","coding":true,"chat":"` + hs + `"}`, "/v1/me/chat-payer?chat=" + hs + "&coding=1"},
		{`{"connection":"c1","project":"ws_1&coding=1"}`, "/v1/me/chat-payer?project=ws_1%26coding%3D1"},
	} {
		e := &orgChatNewEngine{}
		if _, err := methods["factory.org_chat_payer"].call(e, json.RawMessage(c.params)); err != nil {
			t.Fatalf("%s: %v", c.params, err)
		}
		if e.sent.Path != c.path {
			t.Fatalf("%s asked %s, want %s", c.params, e.sent.Path, c.path)
		}
	}
	for _, bad := range []string{
		`{"connection":"c1","project":"../x"}`,
		`{"connection":"c1","coding":true,"chat":"ch_01J00000000000000000000000"}`,
		`{"connection":"c1","chat":"` + hs + `"}`,
		`{"connection":"c1","coding":true,"project":"ws_1"}`,
	} {
		if _, err := methods["factory.org_chat_payer"].call(&orgChatNewEngine{}, json.RawMessage(bad)); err == nil {
			t.Fatalf("%s was accepted", bad)
		}
	}
	if got := withFactoryOrgMySpaceFeature(Hello{}, &orgSpaceEngine{}); !slices.Contains(got.Features, FeatureOrgChatPayer) {
		t.Fatalf("hello lacks %s: %v", FeatureOrgChatPayer, got.Features)
	}
}
