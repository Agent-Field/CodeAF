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
	"github.com/Agent-Field/codeaf/internal/session"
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

// ONLY WORK THAT MOVES WITHOUT THE PERSON KEEPS A MARKED CONVERSATION HELD
// (review round 5): a task paused, interrupted, proposed, held, on your call,
// or waiting on one of those, waits for the person, so a send opens the
// conversation again with its mark. A task running, one queued behind the
// machine, and one waiting on a running task keep it held, and the send is
// refused busy.
func TestOnlyWorkThatMovesWithoutThePersonKeepsAMarkedConversationHeld(t *testing.T) {
	cases := map[string]struct {
		tasks []session.AppTaskView
		busy  bool
	}{
		"paused":         {tasks: []session.AppTaskView{{ID: "1", State: "paused"}}},
		"interrupted":    {tasks: []session.AppTaskView{{ID: "1", State: "interrupted"}}},
		"proposed":       {tasks: []session.AppTaskView{{ID: "1", State: "proposed"}}},
		"held":           {tasks: []session.AppTaskView{{ID: "1", State: "held"}}},
		"your call":      {tasks: []session.AppTaskView{{ID: "1", State: "your_call"}}},
		"unknown word":   {tasks: []session.AppTaskView{{ID: "1", State: "incomplete"}}},
		"on your call":   {tasks: []session.AppTaskView{{ID: "1", State: "your_call"}, {ID: "2", State: "waiting", Waits: []string{"1"}}}},
		"undriven":       {tasks: []session.AppTaskView{{ID: "1", State: "waiting"}}},
		"running":        {tasks: []session.AppTaskView{{ID: "1", State: "running"}}, busy: true},
		"on the machine": {tasks: []session.AppTaskView{{ID: "1", State: "waiting", Waiting: "Waiting for this computer"}}, busy: true},
		"on a running":   {tasks: []session.AppTaskView{{ID: "1", State: "running"}, {ID: "2", State: "waiting", Waits: []string{"1"}}}, busy: true},
		"on done work":   {tasks: []session.AppTaskView{{ID: "1", State: "done"}, {ID: "2", State: "waiting", Waits: []string{"1"}}}, busy: true},
		"on an unknown":  {tasks: []session.AppTaskView{{ID: "2", State: "waiting", Waits: []string{"9"}}}, busy: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			asks := &openAsks{}
			backend := newFakeBackend(newAppRecorder(), asks.open)
			defer backend.Close()
			agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			a, _ := backend.find(agent.ID)
			var conv *fakeConversation
			backend.locked(func() { conv = a.live.conn.Conv.(*fakeConversation) })
			conv.mu.Lock()
			conv.appTasks = c.tasks
			conv.mu.Unlock()
			opened := len(asks.asks)
			_, setErr := backend.SetOffComputer(agent.ID)
			if c.busy != (wireCode(setErr) == appwire.CodeBusy) {
				t.Fatalf("the mark answered %v", setErr)
			}
			_, sendErr := backend.Send(agent.ID, "hello", "")
			if busy := wireCode(sendErr) == appwire.CodeBusy; busy != c.busy {
				t.Fatalf("a send answered %v, want busy %v", sendErr, c.busy)
			}
			if !c.busy && (len(asks.asks) == opened || !asks.last(t).OffComputer) {
				t.Fatalf("the send did not open the conversation again off this computer (%d opens)", len(asks.asks)-opened)
			}
		})
	}
}
