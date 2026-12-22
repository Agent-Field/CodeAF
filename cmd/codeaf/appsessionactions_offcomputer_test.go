package main

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// A CONVERSATION KEPT OFF THIS COMPUTER IS SHOWN NO TASK OR PROGRAM DOOR, AND
// ASKING THROUGH ONE ANYWAY IS REFUSED BEFORE ANYTHING IS CLAIMED OR STARTED,
// under either mark and for one marked after it was made. Memory is not work
// on this computer and stays.
func TestAConversationKeptOffThisComputerIsShownAndGivenNoWorkDoor(t *testing.T) {
	for _, mark := range []struct {
		name  string
		ask   appwire.CreateAsk
		later bool
	}{
		{name: "app tools only", ask: appwire.CreateAsk{AppToolsOnly: true}},
		{name: "off computer", ask: appwire.CreateAsk{OffComputer: true}},
		{name: "marked after it was made", later: true},
	} {
		t.Run(mark.name, func(t *testing.T) {
			h := newActionHarness(t)
			ask := mark.ask
			ask.Workspace = t.TempDir()
			made, err := mustCreate(t, h.b, ask)
			if err != nil {
				t.Fatal(err)
			}
			agent := made.ID
			if mark.later {
				if _, err := h.b.SetOffComputer(agent); err != nil {
					t.Fatal(err)
				}
			}
			raw, e := h.w.call("session.actions", appwire.ActionsParams{Agent: agent})
			if e != nil {
				t.Fatal(e)
			}
			var caps appwire.ActionCapabilities
			if err := json.Unmarshal(raw, &caps); err != nil {
				t.Fatal(err)
			}
			if len(caps.Actions) != 3 {
				t.Fatalf("capabilities: %+v", caps)
			}
			words := session.ErrOffComputerWork.Error()
			task, program, memory := caps.Actions[0], caps.Actions[1], caps.Actions[2]
			if task.Action != appwire.ActionTaskStart || task.Available || task.Why != words || len(task.Efforts) != 0 {
				t.Errorf("task.start for a conversation kept off this computer: %+v", task)
			}
			if program.Action != appwire.ActionProgramStart || program.Available || program.Why != words || len(program.Programs) != 0 {
				t.Errorf("program.start for a conversation kept off this computer: %+v", program)
			}
			if memory.Action != appwire.ActionMemoryRemember || !memory.Available {
				t.Errorf("memory.remember was taken away too: %+v", memory)
			}

			_, e = h.w.act(taskAsk(agent, "t-off", "fix the nil map crash"))
			wantCode(t, e, appwire.CodeBadParams)
			if e.Message != words {
				t.Errorf("the task refusal says %q", e.Message)
			}
			_, e = h.w.act(programAsk(agent, "p-off", "review", ""))
			wantCode(t, e, appwire.CodeBadParams)
			if tasks, delegate, _ := h.p.counts(); tasks != 0 || delegate != 0 {
				t.Fatalf("a producer ran: %d tasks, %d programs", tasks, delegate)
			}
			if files := h.claimFiles(); len(files) != 0 {
				t.Fatalf("a refused start left a claim: %v", files)
			}
			if _, e := h.w.act(memoryAsk(agent, "m-on", "the deploy key lives in the vault", "")); e != nil {
				t.Fatalf("remembering was refused: %+v", e)
			}
		})
	}
}
