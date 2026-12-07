package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// A TURN'S END NAMES THE MESSAGE THAT STARTED IT. A client that hands a
// conversation one piece of work (a Personal task given to its doer) sends it
// with its own client_id, and turn.done carries that same id back, so the
// client settles exactly that work when the turn ends, however the turn ended
// and however close behind the send its end arrives. A turn the client
// started without an id ends without one.
func TestTurnDoneNamesTheClientIDOfTheMessageThatStartedIt(t *testing.T) {
	conv := &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}}
	backend, rec, agent := workBackend(t, conv)
	ended := func(turn uint64) appwire.TurnDone {
		t.Helper()
		var done appwire.TurnDone
		rec.waitFor(t, 5*time.Second, func(event string, data any) bool {
			got, ok := data.(appwire.TurnDone)
			if event != appwire.EventTurnDone || !ok || got.Agent != agent.ID || got.Turn != turn {
				return false
			}
			done = got
			return true
		})
		return done
	}
	turn, err := backend.Send(agent.ID, "Run false once and report its status.", "ws-task-7")
	if err != nil {
		t.Fatal(err)
	}
	if done := ended(turn); done.ClientID != "ws-task-7" {
		t.Fatalf("turn.done = %+v, want the starting message's client_id ws-task-7", done)
	}
	turn, err = backend.Send(agent.ID, "And once more.", "")
	if err != nil {
		t.Fatal(err)
	}
	if done := ended(turn); done.ClientID != "" {
		t.Fatalf("a turn started without a client_id ended naming %q", done.ClientID)
	}
}
