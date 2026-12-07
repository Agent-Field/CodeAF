package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

// THE PERSON'S LINE ON A CREW'S LOG NAMES THE TURN ITS WORDS OPENED: a message
// to a member is logged for the manager with the member and that member's
// conversation turn, the same pair as the person's entry in that
// conversation, so a reader places the line among the entries in true order.
func TestAppCrewLogPersonLineNamesTheTurnItOpened(t *testing.T) {
	conv := &fakeConversation{script: []session.Event{{Kind: session.EventTextDelta, Text: "on it"}}}
	backend, _, manager, crew := crewBackendOn(t, conv)
	const member = "b0b0b0b0"
	a := backend.agent(member)
	backend.locked(func() {
		a.transcript = "/state/v3/places/proj/b0b0b0b0/transcript.jsonl"
		a.view.Workspace = manager.Workspace
	})
	entry, err := backend.CrewMessage(appwire.CrewMessage{Crew: crew, To: member, Text: "check the login page"})
	if err != nil || entry.Agent != member || entry.Turn == 0 {
		t.Fatalf("the message to the member = %+v %v", entry, err)
	}
	lines, _, err := backend.CrewLog(crew, "", 0)
	if err != nil || len(lines) == 0 {
		t.Fatalf("crew log = %+v %v", lines, err)
	}
	you := lines[len(lines)-1]
	if you.Kind != teamstore.KindYou || you.Agent != member || you.AgentTurn != entry.Turn {
		t.Fatalf("the person's line = %+v, want agent %s turn %d", you, member, entry.Turn)
	}
}
