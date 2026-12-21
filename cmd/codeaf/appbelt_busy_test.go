package main

// A MARK KEPT WHILE THE CONVERSATION ANSWERS (review of 2026-12-21).
//
// agents.set_off_computer and agents.set_app_tools_only refused busy keep the
// mark, while the conversation this process holds still has the belt it was
// opened with. Until it is opened again its views say that belt, so the desk
// keeps asking, and a crew counts it as one that can use this computer; it is
// opened again with its mark when its reply ends, and a send opens it again
// before its turn.

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

func TestABusyRefusalSaysTheHeldBeltUntilTheConversationIsOpenedAgainWithItsMark(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a, err := backend.find(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	var live *appLive
	backend.locked(func() { live = a.live; live.running = true })
	opened := len(asks.asks)
	if _, err := backend.SetOffComputer(agent.ID); wireCode(err) != appwire.CodeBusy {
		t.Fatalf("want busy, got %v", err)
	}
	shown := func() (row, open bool) {
		t.Helper()
		// A row is dressed as agents.list dresses each one.
		listed := appwire.Agent{ID: agent.ID}
		backend.dressState(&listed)
		row = listed.OffComputer
		view, err := backend.OpenAgent(agent.ID)
		if err != nil {
			t.Fatal(err)
		}
		return row, view.OffComputer
	}
	if row, open := shown(); row || open {
		t.Fatalf("the views say kept (row %v, open %v) while the held conversation has the whole belt", row, open)
	}
	if r, err := backend.heldReach(agent.ID); err != nil || r.kept() {
		t.Fatalf("a crew reads the held conversation as kept: %+v %v", r, err)
	}
	appClientToolsBackend.Store(backend)
	defer appClientToolsBackend.CompareAndSwap(backend, nil)
	var transcript string
	backend.locked(func() { transcript = a.transcript })
	if appAgentID(transcript) != agent.ID {
		t.Fatalf("the agent's transcript %q does not name it", transcript)
	}
	if reaches, err := appReachesComputer(teamstore.Member{File: transcript}); err != nil || !reaches {
		t.Fatalf("a kept crew reads the held conversation as one that cannot use this computer (%v, %v)", reaches, err)
	}
	// The reply ends: the conversation is opened again with its mark, before
	// anything else starts on it.
	backend.locked(func() { live.running = false })
	backend.sendQueued(a, live)
	if len(asks.asks) != opened+1 || !asks.last(t).OffComputer {
		t.Fatalf("the reply's end did not open it again off the computer (%d opens)", len(asks.asks)-opened)
	}
	if row, open := shown(); !row || !open {
		t.Fatalf("after it was opened again the views say row %v, open %v", row, open)
	}
	if _, err := backend.SetOffComputer(agent.ID); err != nil || len(asks.asks) != opened+1 {
		t.Fatalf("asking again opened it again (%v)", err)
	}
}

func TestASendOnAHeldConversationWiderThanItsMarkOpensItAgainFirst(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a, err := backend.find(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	var wide *fakeConversation
	backend.locked(func() { a.live.running = true; wide = a.live.conn.Conv.(*fakeConversation) })
	opened := len(asks.asks)
	if _, err := backend.SetAppToolsOnly(agent.ID); wireCode(err) != appwire.CodeBusy {
		t.Fatalf("want busy, got %v", err)
	}
	listed := appwire.Agent{ID: agent.ID}
	backend.dressState(&listed)
	if listed.AppToolsOnly || listed.OffComputer {
		t.Fatalf("the row says kept (%v, %v) while the held conversation has the whole belt", listed.AppToolsOnly, listed.OffComputer)
	}
	// Its reply ended where nothing opened it again (a compaction, say): the
	// person's next message opens it with its mark first.
	backend.locked(func() { a.live.running = false })
	if _, err := backend.Send(agent.ID, "carry on", ""); err != nil {
		t.Fatal(err)
	}
	if len(asks.asks) != opened+1 || !asks.last(t).AppToolsOnly {
		t.Fatalf("the send was not preceded by an app-tools-only open (%d opens)", len(asks.asks)-opened)
	}
	wide.mu.Lock()
	leaked := len(wide.texts)
	wide.mu.Unlock()
	if leaked != 0 {
		t.Fatal("the send reached the conversation opened with the whole belt")
	}
}
