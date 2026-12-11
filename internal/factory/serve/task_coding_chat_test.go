package serve

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestTaskCodingChatResumesOnItsOwnRunnerAndKeepsTheOldConversation(t *testing.T) {
	o, project := taskOrg(t, "edit")
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	first := attachSessionRunner(t, o.h, o.tokens["santosh"], "santosh")
	task := o.task(t, "santosh", project, api.TaskCreate{Title: "Build the window",
		DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	open := api.AgentChatNew{Title: task.Title, Task: task.ID, RunOn: api.ChatRunOnRunnerPrefix + first.RunnerID}
	var original api.AgentChat
	o.do(t, "santosh", "POST", project+"/chats", -1, open, 201, &original)
	keepContractEntry(t, filepath.Join(o.h.chatDir(task.WS, "santosh", original.ID), agentEntriesFile),
		api.AgentEntry{Seq: 1, By: "santosh", Text: "Progress from my original computer"})

	var replacement api.WorkerAttached
	o.do(t, "santosh", "POST", "/v1/runners/attach", -1, api.WorkerAttach{Name: "Replacement Mac", Machine: "replacement", OS: "darwin"}, 201, &replacement)
	open.RunOn = api.ChatRunOnRunnerPrefix + replacement.RunnerID
	var next, again api.AgentChat
	o.do(t, "santosh", "POST", project+"/chats", -1, open, 201, &next)
	o.do(t, "santosh", "POST", project+"/chats", -1, open, 200, &again)
	if next.ID == "" || next.ID == original.ID || again.ID != next.ID || again.Task != task.ID || again.RunOn != open.RunOn {
		t.Fatalf("the replacement runner did not get its own reusable task chat: old %+v, new %+v, reopened %+v", original, next, again)
	}
	var nextPane api.WorkstreamAgent
	o.do(t, "santosh", "GET", project+"/agent?chat="+next.ID, -1, nil, 200, &nextPane)
	if nextPane.LocalCannot == nil || *nextPane.LocalCannot != "" || len(nextPane.Entries) != 0 || len(turns) != 0 {
		t.Fatalf("the replacement chat is not a fresh runner chat: %+v, turns %d", nextPane, len(turns))
	}

	open.RunOn = original.RunOn
	o.do(t, "santosh", "POST", project+"/chats", -1, open, 200, &again)
	var oldPane api.WorkstreamAgent
	o.do(t, "santosh", "GET", project+"/agent?chat="+original.ID, -1, nil, 200, &oldPane)
	if again.ID != original.ID || again.RunOn != original.RunOn || len(oldPane.Entries) != 1 || oldPane.Entries[0].Text != "Progress from my original computer" {
		t.Fatalf("the original runner lost its conversation: original %+v, reopened %+v, entries %+v", original, again, oldPane.Entries)
	}
}

func TestAnAssigneeCanOpenOnePrivateCodingChatAndShareTheResultOnTheTask(t *testing.T) {
	o, project := taskOrg(t, "edit")
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	attachSessionRunner(t, o.h, o.tokens["abir"], "abir")
	var runners api.Runners
	o.do(t, "abir", "GET", "/v1/runners", -1, nil, 200, &runners)
	runOn := api.ChatRunOnRunnerPrefix + runners.Runners[0].ID

	brief := &factory.TaskBrief{Goal: "Demonstrate a native window", Deliverable: "A Swift source file", Acceptance: []string{"Builds on macOS", "Has a window"}}
	original := o.task(t, "santosh", project, api.TaskCreate{Title: "Build the window", Brief: brief,
		DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "Santosh"}})
	path := project + "/tasks/" + original.ID
	recipient := factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir"}
	doer := factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir"}
	var handed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path, original.Rev, factory.TaskPatch{Owner: &recipient, DoneBy: &doer}, 200, &handed)
	if handed.Owner.ID != "abir" || handed.DoneBy.ID != "abir" || handed.State != factory.TaskUpNext || handed.Brief == nil || handed.Brief.Deliverable != brief.Deliverable {
		t.Fatalf("handoff did not preserve the ready task and its brief: %+v", handed)
	}

	open := api.AgentChatNew{Title: "Work on the window", Task: original.ID, RunOn: runOn}
	o.do(t, "abir", "POST", project+"/chats", -1, api.AgentChatNew{Task: original.ID}, 422, nil)
	o.do(t, "abir", "POST", project+"/chats", -1, api.AgentChatNew{Task: "tk_missing", RunOn: runOn}, 404, nil)
	blocked := o.task(t, "abir", project, api.TaskCreate{Title: "Package the game", WaitingOn: []string{original.ID}, DoneBy: doer})
	o.do(t, "abir", "POST", project+"/chats", -1, api.AgentChatNew{Task: blocked.ID, RunOn: runOn}, 409, nil)
	attachSessionRunner(t, o.h, o.tokens["santosh"], "santosh")
	o.do(t, "santosh", "GET", "/v1/runners", -1, nil, 200, &runners)
	o.do(t, "santosh", "POST", project+"/chats", -1, api.AgentChatNew{Task: original.ID, RunOn: api.ChatRunOnRunnerPrefix + runners.Runners[0].ID}, 403, nil)

	var chat, again api.AgentChat
	o.do(t, "abir", "POST", project+"/chats", -1, open, 201, &chat)
	o.do(t, "abir", "POST", project+"/chats", -1, open, 200, &again)
	if chat.ID == "" || chat.ID != again.ID || again.Task != handed.ID || again.RunOn != runOn {
		t.Fatalf("reopening did not resume the task's runner chat: %+v / %+v", chat, again)
	}
	var hidden api.AgentChatList
	o.do(t, "santosh", "GET", project+"/chats", -1, nil, 200, &hidden)
	if len(hidden.Chats)+len(hidden.Others) != 0 {
		t.Fatalf("the task owner's teammate can see the private chat: %+v", hidden)
	}
	var pane api.WorkstreamAgent
	o.do(t, "abir", "GET", project+"/agent?chat="+chat.ID, -1, nil, 200, &pane)
	if pane.Cannot != api.ChatRunsElsewhereWords || pane.LocalCannot == nil || *pane.LocalCannot != "" || len(turns) != 0 {
		t.Fatalf("chat is not ready on the assignee's runner: %+v, turns %d", pane, len(turns))
	}

	var file api.WorkstreamFile
	o.do(t, "abir", "POST", project+"/files", -1, api.FileNew{Kind: "upload", Name: "Window.swift", Mime: "text/plain", Data: []byte("import SwiftUI\n")}, 201, &file)
	usedBy := []string{handed.ID}
	o.do(t, "abir", "PATCH", project+"/files/"+file.ID, file.Rev, api.FilePatch{UsedBy: &usedBy}, 200, nil)
	o.do(t, "abir", "POST", path+"/comment", -1, map[string]string{"text": "Built and checked the window. Attached Window.swift."}, 201, nil)
	done := factory.TaskDone
	o.do(t, "abir", "PATCH", path, handed.Rev, factory.TaskPatch{State: &done}, 200, nil)

	var files struct{ Files []api.WorkstreamFile }
	o.do(t, "santosh", "GET", project+"/files", -1, nil, 200, &files)
	var activity api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", path+"/events", -1, nil, 200, &activity)
	found := false
	for _, event := range activity.Events {
		if event.By.ID == "abir" && event.Text == "Built and checked the window. Attached Window.swift." {
			found = true
		}
	}
	attached := slices.ContainsFunc(files.Files, func(result api.WorkstreamFile) bool {
		return result.ID == file.ID && result.Name == "Window.swift" && slices.Equal(result.UsedBy, usedBy)
	})
	if !found || !attached {
		t.Fatalf("the person who handed off the task cannot read its result: %+v, %+v", files, activity)
	}
}

func TestTaskCodingChatRechecksEligibilityWithoutClosingHistory(t *testing.T) {
	o, project := taskOrg(t, "edit")
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0.1, &turns))
	runner := attachSessionRunner(t, o.h, o.tokens["santosh"], "santosh")
	doer := factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}
	task := o.task(t, "santosh", project, api.TaskCreate{Title: "Build the window", DoneBy: doer})
	prerequisite := o.task(t, "santosh", project, api.TaskCreate{Title: "Choose a layout", DoneBy: doer})
	taskPath := project + "/tasks/" + task.ID
	var chat api.AgentChat
	o.do(t, "santosh", "POST", project+"/chats", -1, api.AgentChatNew{Task: task.ID, RunOn: api.ChatRunOnRunnerPrefix + runner.RunnerID}, 201, &chat)
	keepContractEntry(t, filepath.Join(o.h.chatDir(task.WS, "santosh", chat.ID), agentEntriesFile),
		api.AgentEntry{Seq: 1, By: "santosh", Text: "Already saved in the chat."})
	checkPane := func(want string) {
		t.Helper()
		var pane api.WorkstreamAgent
		o.do(t, "santosh", "GET", project+"/agent?chat="+chat.ID, -1, nil, 200, &pane)
		if pane.Cannot != api.ChatRunsElsewhereWords || pane.LocalCannot == nil || *pane.LocalCannot != want {
			t.Fatalf("runner eligibility = %+v; want %q", pane, want)
		}
		if len(pane.Entries) != 1 || pane.Entries[0].Text != "Already saved in the chat." {
			t.Fatalf("runner chat lost existing messages: %+v", pane.Entries)
		}
	}

	checkPane("")
	waits := []string{prerequisite.ID}
	var changed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", taskPath, task.Rev, factory.TaskPatch{WaitingOn: &waits}, 200, &changed)
	checkPane("this task is not ready to work on")
	done := factory.TaskDone
	o.do(t, "santosh", "PATCH", project+"/tasks/"+prerequisite.ID, prerequisite.Rev, factory.TaskPatch{State: &done}, 200, nil)
	checkPane("")

	recipient := factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir"}
	doer.ID = "abir"
	o.do(t, "santosh", "PATCH", taskPath, changed.Rev, factory.TaskPatch{Owner: &recipient, DoneBy: &doer}, 200, nil)
	checkPane("only the assignee can start working on this task with an agent")
}
