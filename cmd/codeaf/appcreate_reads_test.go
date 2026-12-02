package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// A NEW CHAT'S FIRST MESSAGE KEEPS WHAT THE APP READ TO WRITE IT, exactly as
// a later agents.send does: agents.create's reads are on the first live entry
// and on the record a new backend reads back. A read that says it is whole
// while cut, or reads with no first message, refuse the create and make
// nothing.
func TestAppCreateKeepsTheFirstMessagesReads(t *testing.T) {
	root := resolvedTempDir(t)
	model, workspace := wakeEnvironment(t, root)
	rec := newAppRecorder()
	first := newAppBackend(rec, appOpenInProcess)
	closed := false
	defer func() {
		if !closed {
			first.Close()
		}
	}()

	lying := appCutRead()
	lying.Complete = true
	said := "compare these specs"
	for _, bad := range []appwire.CreateAsk{
		{Workspace: workspace, Text: "x", Said: &said, ClientID: "c-x", Reads: []appwire.MessageRead{lying}},
		{Workspace: workspace, ClientID: "c-y", Reads: []appwire.MessageRead{appCutRead()}},
	} {
		if _, err := first.CreateAgent(bad); wireCode(err) != appwire.CodeBadParams {
			t.Fatalf("create with %+v answered %v", bad.Reads, err)
		}
	}
	if listed, err := first.ListAgentsIn("", "all", ""); err != nil || len(listed) != 0 {
		t.Fatalf("a refused create left %d conversations (%v)", len(listed), err)
	}

	expanded := "compare these specs\n\nSpecs:\n- docs/a.md\n- https://example.com/b"
	reads := []appwire.MessageRead{appSpecsRead(), appCutRead()}
	agent, err := first.CreateAgent(appwire.CreateAsk{Workspace: workspace, Text: expanded, Said: &said, ClientID: "c-1", Reads: reads})
	if err != nil {
		t.Fatal(err)
	}
	live := appLiveUser(t, rec, "c-1")
	if live.Text != said || !reflect.DeepEqual(live.Reads, reads) {
		t.Fatalf("the first live entry = %+v", live)
	}
	appTurnDoneFor(t, rec, live.Turn)
	sent := false
	for _, request := range appModelRequests(model) {
		if strings.Contains(strings.Join(request.texts(), "\n"), expanded) {
			sent = true
		}
	}
	if !sent {
		t.Fatal("the model was not sent the expanded first words")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true

	second := newAppBackend(newAppRecorder(), appOpenInProcess)
	defer second.Close()
	entries, _, err := second.Entries(agent.ID, "", appwire.MaxEntries)
	if err != nil {
		t.Fatal(err)
	}
	users := appUsersOf(entries)
	if len(users) != 1 || users[0].Text != said || !reflect.DeepEqual(users[0].Reads, reads) {
		t.Fatalf("the first message reopened as %+v", users)
	}
}
