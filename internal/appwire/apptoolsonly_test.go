package appwire

import "testing"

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
