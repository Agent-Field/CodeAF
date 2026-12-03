package session

import (
	"encoding/json"
	"strings"
	"testing"
)

func appDoor() *clientToolsFakeDoor {
	return &clientToolsFakeDoor{version: 1, sets: []ClientToolSet{{ID: "afi.app", Instructions: "You are Afi in the app.",
		Tools: []ClientTool{{Name: "work_project", Description: "Draft a project card.", InputSchema: json.RawMessage(`{"type":"object"}`), Category: ActionCreate}}}}}
}

// An app that brings its own tools introduces the assistant to the person
// itself, so the page under it opens without a name of its own; every other
// conversation's page opens exactly as before, and a child of an app
// conversation, which loses the app's tools, gets the ordinary opening back.
func TestAnAppConversationOpensWithoutTheEnginesName(t *testing.T) {
	plain := renderSystem(Config{profile: profileFull})
	if !strings.HasPrefix(plain, "You are codeaf: a working colleague in a conversation.") {
		t.Fatalf("a conversation with no app changed its opening:\n%.300s", plain)
	}
	app := renderSystem(Config{ClientTools: appDoor(), profile: profileFull})
	opening := app[:strings.Index(app, "\n\n")]
	if strings.Contains(opening, "You are codeaf") || strings.Contains(opening, "colleague") {
		t.Fatalf("an app conversation still opens with the engine's own name:\n%s", opening)
	}
	if !strings.Contains(opening, "app") {
		t.Fatalf("the app opening does not say the app introduces the assistant:\n%s", opening)
	}
	// Since 06411d0bd6 the app opening carries the cause-marker rule as its
	// second paragraph; the page after the whole opening is the engine's own.
	if !strings.HasPrefix(app, appOpening) {
		t.Fatalf("the app page does not open with the app opening and its cause-marker rule:\n%.600s", app)
	}
	if rest := app[len(appOpening):]; !strings.Contains(plain, strings.SplitN(rest, "\n## Tools from the app", 2)[0][:2000]) {
		t.Fatal("the app page changed more than its opening")
	}
	if child := clientToolsWithoutSections(app); !strings.HasPrefix(child, "You are codeaf: a working colleague in a conversation.") {
		t.Fatalf("a child of an app conversation kept the app opening:\n%.300s", child)
	}
}
