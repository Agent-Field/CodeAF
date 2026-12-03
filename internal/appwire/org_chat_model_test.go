package appwire

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
)

type orgChatModelEngine struct {
	factoryEngine
	req OrgRequest
}

func (e *orgChatModelEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, out any) error {
	e.req = req
	return json.Unmarshal([]byte(`{"id":"ch_x","model":"vendor/model-a"}`), out)
}

// factory.org_workstream_chat_new carries the model the chat answers on to
// the server, and refuses a model id with spaces before calling it.
func TestOrgChatNewCarriesItsModel(t *testing.T) {
	e := &orgChatModelEngine{}
	_, err := methods["factory.org_workstream_chat_new"].call(e, json.RawMessage(`{"connection":"c1","id":"ws_a","model":" vendor/model-a "}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := e.req.Body.(map[string]any)
	if body["model"] != "vendor/model-a" {
		t.Fatalf("body = %#v", e.req.Body)
	}
	if _, err := methods["factory.org_workstream_chat_new"].call(e, json.RawMessage(`{"connection":"c1","id":"ws_a","model":"two words"}`)); err == nil {
		t.Fatal("a model id with a space was sent")
	}
	if got := withBigWork3Features(Hello{}, &orgSpaceEngine{}); !slices.Contains(got.Features, FeatureOrgChatModel) {
		t.Fatalf("hello lacks %s", FeatureOrgChatModel)
	}
}
