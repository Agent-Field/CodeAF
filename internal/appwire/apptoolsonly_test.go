package appwire

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

// hostedFakeEngine serves organization chats, so a create with org reaches the
// checks that belong to one.
type hostedFakeEngine struct{ fakeEngine }

func (*hostedFakeEngine) HostedList(string) (HostedListResult, error) {
	return HostedListResult{}, nil
}

// agents.create hands the engine the app's word to keep an agent off this
// computer, and refuses it with org: a chat on an organization's server never
// had this computer, and a word that does nothing there would say it did.
func TestCreateCarriesAppToolsOnlyAndRefusesItWithOrg(t *testing.T) {
	engine := &hostedFakeEngine{}
	w := startWireOver(t, engine, &engine.fakeEngine)
	w.next()
	w.send(`{"id":1,"method":"agents.create","params":{"workspace":"/w","app_tools_only":true}}`)
	if got := w.next(); got["error"] != nil {
		t.Fatalf("create = %v", got)
	}
	engine.fakeEngine.mu.Lock()
	created := engine.fakeEngine.created
	engine.fakeEngine.mu.Unlock()
	if !created.AppToolsOnly {
		t.Fatal("app_tools_only did not reach the engine")
	}
	w.send(`{"id":2,"method":"agents.create","params":{"org":"c1","app_tools_only":true}}`)
	if failure, _ := w.next()["error"].(map[string]any); failure["code"] != CodeBadParams {
		t.Fatalf("app_tools_only with org = %v", failure)
	}
}

type appToolsOnlySetEngine struct {
	fakeEngine
	marked []string
}

func (e *appToolsOnlySetEngine) SetAppToolsOnly(id string) (AppToolsOnlySet, error) {
	if id == "missing" {
		return AppToolsOnlySet{}, Errorf(CodeNotFound, "there is no conversation with id missing")
	}
	e.marked = append(e.marked, id)
	return AppToolsOnlySet{AgentID: id, AppToolsOnly: true}, nil
}

// agents.set_app_tools_only marks an agent made before the word existed. It is
// announced only by an engine that keeps the mark, refuses an organization's
// chat as agents.create refuses the word there, and names what it needs.
func TestSetAppToolsOnlyIsAnnouncedServedAndRefusesAnOrgChat(t *testing.T) {
	engine := &appToolsOnlySetEngine{}
	w := startWireOver(t, engine, &engine.fakeEngine)
	if !slices.Contains(features(w.next()), FeatureAgentsSetAppToolsOnly) {
		t.Fatal("hello lacks agents.set_app_tools_only")
	}
	w.send(`{"id":1,"method":"agents.set_app_tools_only","params":{"agent_id":"a1"}}`)
	got := w.next()
	if want := map[string]any{"agent_id": "a1", "app_tools_only": true}; got["error"] != nil || !reflect.DeepEqual(got["result"], want) {
		t.Fatalf("set = %v", got)
	}
	for _, tc := range []struct{ params, code, message string }{
		{`{}`, CodeBadParams, "agents.set_app_tools_only needs an agent_id"},
		{`{"agent_id":"hs_0123456789abcdef01234567_c1"}`, CodeBadParams, "app_tools_only goes with a chat on this computer"},
		{`{"agent_id":"missing"}`, CodeNotFound, "there is no conversation with id missing"},
	} {
		_, err := methods["agents.set_app_tools_only"].call(&appToolsOnlySetEngine{}, json.RawMessage(tc.params))
		failure, ok := err.(*Error)
		if !ok || failure.Code != tc.code || failure.Message != tc.message {
			t.Fatalf("params %s = %v, want %s: %s", tc.params, err, tc.code, tc.message)
		}
	}
	plain := startWire(t, &fakeEngine{})
	if slices.Contains(features(plain.next()), FeatureAgentsSetAppToolsOnly) {
		t.Fatal("an engine without the door announced agents.set_app_tools_only")
	}
	plain.send(`{"id":2,"method":"agents.set_app_tools_only","params":{"agent_id":"a1"}}`)
	if failure, _ := plain.next()["error"].(map[string]any); failure["code"] != CodeUnknownMethod {
		t.Fatalf("an engine without the door = %v", failure)
	}
}
