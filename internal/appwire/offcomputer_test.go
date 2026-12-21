package appwire

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

type offComputerEngine struct {
	fakeEngine
	marked []string
}

func (e *offComputerEngine) SetOffComputer(id string) (OffComputerSet, error) {
	if id == "missing" {
		return OffComputerSet{}, Errorf(CodeNotFound, "there is no conversation with id missing")
	}
	e.marked = append(e.marked, id)
	return OffComputerSet{AgentID: id, OffComputer: true}, nil
}

// THE HOME AFI'S MARK ON THE WIRE (owner, 2026-12-20): one hello word, said
// only by an engine that keeps the mark; agents.set_off_computer served there
// and refused for an organization's chat; agents.create carrying off_computer
// to the engine and refusing it with org.
func TestOffComputerIsAnnouncedServedCarriedAndRefusedForAnOrgChat(t *testing.T) {
	engine := &offComputerEngine{}
	w := startWireOver(t, engine, &engine.fakeEngine)
	if !slices.Contains(features(w.next()), FeatureAgentsOffComputer) {
		t.Fatal("hello lacks agents.off_computer")
	}
	w.send(`{"id":1,"method":"agents.set_off_computer","params":{"agent_id":"a1"}}`)
	got := w.next()
	if want := map[string]any{"agent_id": "a1", "off_computer": true}; got["error"] != nil || !reflect.DeepEqual(got["result"], want) {
		t.Fatalf("set = %v", got)
	}
	if !slices.Equal(engine.marked, []string{"a1"}) {
		t.Fatalf("the engine marked %v", engine.marked)
	}
	for _, tc := range []struct{ params, code, message string }{
		{`{}`, CodeBadParams, "agents.set_off_computer needs an agent_id"},
		{`{"agent_id":"hs_0123456789abcdef01234567_c1"}`, CodeBadParams, "off_computer goes with a chat on this computer"},
		{`{"agent_id":"missing"}`, CodeNotFound, "there is no conversation with id missing"},
	} {
		_, err := methods["agents.set_off_computer"].call(&offComputerEngine{}, json.RawMessage(tc.params))
		failure, ok := err.(*Error)
		if !ok || failure.Code != tc.code || failure.Message != tc.message {
			t.Fatalf("params %s = %v, want %s: %s", tc.params, err, tc.code, tc.message)
		}
	}

	w.send(`{"id":2,"method":"agents.create","params":{"workspace":"/w","off_computer":true}}`)
	if got := w.next(); got["error"] != nil {
		t.Fatalf("create = %v", got)
	}
	engine.fakeEngine.mu.Lock()
	created := engine.fakeEngine.created
	engine.fakeEngine.mu.Unlock()
	if !created.OffComputer || created.AppToolsOnly {
		t.Fatalf("the engine was asked off_computer %v, app_tools_only %v", created.OffComputer, created.AppToolsOnly)
	}

	hosted := &hostedFakeEngine{}
	org := startWireOver(t, hosted, &hosted.fakeEngine)
	org.next()
	org.send(`{"id":3,"method":"agents.create","params":{"org":"c1","off_computer":true}}`)
	if failure, _ := org.next()["error"].(map[string]any); failure["code"] != CodeBadParams || failure["message"] != "off_computer goes with a chat on this computer" {
		t.Fatalf("off_computer with org = %v", failure)
	}

	plain := startWire(t, &fakeEngine{})
	if slices.Contains(features(plain.next()), FeatureAgentsOffComputer) {
		t.Fatal("an engine without the mark announced agents.off_computer")
	}
	plain.send(`{"id":4,"method":"agents.set_off_computer","params":{"agent_id":"a1"}}`)
	if failure, _ := plain.next()["error"].(map[string]any); failure["code"] != CodeUnknownMethod {
		t.Fatalf("an engine without the door = %v", failure)
	}
}

// crews.root.start hands the engine the app's word for a manager it starts.
func TestRootStartCarriesOffComputer(t *testing.T) {
	eng := &startCrews{}
	if _, err := methods["crews.root.start"].call(eng, json.RawMessage(`{"off_computer":true}`)); err != nil {
		t.Fatal(err)
	}
	if !eng.root.OffComputer {
		t.Fatal("off_computer did not reach the engine")
	}
}
