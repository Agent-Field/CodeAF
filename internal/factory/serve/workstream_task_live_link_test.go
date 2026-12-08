package serve

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// chatTaskTurn is a runner for santosh's chat: its turn makes a task for
// itself, marks it running, says one line, then waits for a steer and
// answers it. Everything else answers at once.
type chatTaskTurn struct {
	chat    string
	made    chan string
	working chan struct{}
	steered chan string
	release chan struct{}
}

func newChatTaskTurn(chat string) *chatTaskTurn {
	return &chatTaskTurn{chat: chat, made: make(chan string, 1), working: make(chan struct{}), steered: make(chan string, 1), release: make(chan struct{})}
}

func (c *chatTaskTurn) run(t *testing.T) AgentRunner {
	return func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Chat != c.chat {
			return AgentTurnEnd{}, nil
		}
		door := turn.Door.(interface {
			Work(context.Context, string, json.RawMessage) (string, error)
		})
		line, err := door.Work(ctx, "ws_task_create", json.RawMessage(`{"title":"Pantry rollout notes","request":"Write the rollout notes.","done_by":"this_chat","goal":"The team knows the rollout","deliverable":"Rollout notes in Files","acceptance":["Names every pantry","Has dates"]}`))
		if err != nil {
			t.Errorf("make the task: %v", err)
			c.made <- ""
			return AgentTurnEnd{}, nil
		}
		var made struct{ Task struct{ ID string } }
		_ = json.Unmarshal([]byte(line), &made)
		if _, err := door.Work(ctx, "ws_task_update", json.RawMessage(`{"task":"`+made.Task.ID+`","state":"running"}`)); err != nil {
			t.Errorf("mark it running: %v", err)
			c.made <- ""
			return AgentTurnEnd{}, nil
		}
		c.made <- made.Task.ID
		turn.Step(api.AgentEntryAgent, "Drafting the rollout notes.", "", false)
		close(c.working)
		select {
		case words := <-turn.Steers:
			c.steered <- words
			turn.Step(api.AgentEntryAgent, "Adding the pantry dates.", "", false)
		case <-c.release:
		case <-ctx.Done():
		}
		return AgentTurnEnd{}, nil
	}
}

// E7. A CHAT THAT TAKES UP ITS OWN TASK IS TIED TO IT. Before, a chat that
// marked its task running from its own turn left the task saying running with
// nothing behind it: the task's Working read was empty and a steer from the
// task said nothing was working. Now the task carries the chat and the turn,
// the chat's own person reads that turn's lines from the task and steers the
// turn from it, and someone who may see the task but not the chat reads that
// it is worked in a private chat, never the chat's words.
func TestAChatThatTakesUpItsOwnTaskIsTiedToItAndSteeredFromIt(t *testing.T) {
	o := newWSOrg(t)
	ws, _ := chatsSharedWorkstream(t, o)
	chat := contractChat(t, o, ws, "")
	turns := newChatTaskTurn(chat.ID)
	o.serverMode(t, turns.run(t))
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws+"/agent/messages", -1, api.AgentMessageNew{Text: "Take the rollout notes as a task and do it.", Chat: chat.ID}, 202, nil)
	task := <-turns.made
	if task == "" {
		t.FailNow()
	}
	<-turns.working
	path := "/v1/workstreams/" + ws + "/tasks/" + task + "/work"

	var mine api.TaskWork
	o.do(t, "santosh", "GET", path, -1, nil, 200, &mine)
	if mine.Chat == nil || mine.Chat.Person != "santosh" || mine.Chat.Chat != chat.ID || mine.Chat.Turn == "" || !mine.Chat.Working || mine.Chat.Private != "" {
		t.Fatalf("the chat's person reads the link %+v", mine.Chat)
	}
	if !hasLine(mine.Chat.Entries, "agent", "Drafting the rollout notes.") || !mine.CanSteer {
		t.Fatalf("the chat's person reads %+v, can steer %v", mine.Chat.Entries, mine.CanSteer)
	}

	// abir edits the workstream but the chat is not shared with him.
	var theirs api.TaskWork
	o.do(t, "abir", "GET", path, -1, nil, 200, &theirs)
	if theirs.Chat == nil || theirs.Chat.Private != api.TaskWorkPrivateChat || len(theirs.Chat.Entries) != 0 || theirs.Chat.Chat != "" || theirs.Chat.Turn != "" || theirs.CanSteer {
		t.Fatalf("someone the chat is not shared with reads %+v", theirs.Chat)
	}
	o.do(t, "abir", "POST", path+"/messages", -1, api.TaskSteerNew{Text: "add the dates"}, 403, nil)
	for _, e := range o.taskWorkHeard(t, "abir") {
		if e.ChatEntry != nil {
			t.Fatalf("abir heard the private chat's line %+v", e.ChatEntry)
		}
	}

	// The chat's person steers the chat's turn from the task.
	o.do(t, "santosh", "POST", path+"/messages", -1, api.TaskSteerNew{Text: "add the pantry dates"}, 202, nil)
	if got := <-turns.steered; !strings.Contains(got, "add the pantry dates") {
		t.Fatalf("the chat's turn was handed %q", got)
	}
	o.settle()

	var after api.TaskWork
	o.do(t, "santosh", "GET", path, -1, nil, 200, &after)
	if after.Chat == nil || after.Chat.Working || !hasLine(after.Chat.Entries, "person", "add the pantry dates") || !hasLine(after.Chat.Entries, "agent", "Adding the pantry dates.") {
		t.Fatalf("after the turn the task reads %+v", after.Chat)
	}
	if after.CanSteer {
		t.Fatal("a finished turn can still be steered")
	}
	var refused map[string]string
	o.do(t, "santosh", "POST", path+"/messages", -1, api.TaskSteerNew{Text: "one more thing"}, 409, &refused)
	if refused["reason"] != "idle" {
		t.Fatalf("a steer after the turn = %v", refused)
	}
	heardLine := false
	for _, e := range o.taskWorkHeard(t, "santosh") {
		if e.ChatEntry != nil && e.ChatEntry.Text == "Drafting the rollout notes." {
			heardLine = true
		}
	}
	if !heardLine {
		t.Fatal("the chat's person did not hear the turn's lines on the task")
	}
}

// E7. Once the chat is shared with someone, they read the turn from the task
// too: the chat's own sharing decides, never the task's.
func TestATaskTiedToASharedChatIsReadByThoseItIsSharedWith(t *testing.T) {
	o := newWSOrg(t)
	ws, _ := chatsSharedWorkstream(t, o)
	chat := contractChat(t, o, ws, "")
	turns := newChatTaskTurn(chat.ID)
	o.serverMode(t, turns.run(t))
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws+"/agent/messages", -1, api.AgentMessageNew{Text: "Take the rollout notes as a task and do it.", Chat: chat.ID}, 202, nil)
	task := <-turns.made
	if task == "" {
		t.FailNow()
	}
	<-turns.working
	o.do(t, "santosh", "POST", "/v1/resources/chat/"+chat.ID+"/grants", -1, personGrant("abir", "view"), 201, nil)
	path := "/v1/workstreams/" + ws + "/tasks/" + task + "/work"
	var theirs api.TaskWork
	o.do(t, "abir", "GET", path, -1, nil, 200, &theirs)
	if theirs.Chat == nil || theirs.Chat.Private != "" || !hasLine(theirs.Chat.Entries, "agent", "Drafting the rollout notes.") {
		t.Fatalf("someone the chat is shared with reads %+v", theirs.Chat)
	}
	// A share to read is not a share to write: they read what search would
	// show them (what was said), never the turn's steps, and never steer it.
	for _, e := range theirs.Chat.Entries {
		if e.Kind != api.AgentEntryPerson && e.Kind != api.AgentEntryAgent {
			t.Fatalf("someone the chat is shared with reads a %s line: %+v", e.Kind, e)
		}
	}
	if theirs.CanSteer {
		t.Fatal("someone the chat is shared with may steer it")
	}
	everyone := "everyone"
	var one factory.WorkstreamTask
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws+"/tasks/"+task, -1, nil, 200, &one)
	o.do(t, "santosh", "PATCH", "/v1/workstreams/"+ws+"/tasks/"+task, one.Rev, map[string]any{"owner": map[string]string{"kind": everyone}}, 200, nil)
	o.do(t, "abir", "POST", path+"/messages", -1, api.TaskSteerNew{Text: "add the dates"}, 403, nil)

	// The task says a run is behind it, and Start does not start a second
	// one beside the chat's turn.
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws+"/tasks/"+task, -1, nil, 200, &one)
	if one.Run == nil || !one.Run.Live {
		t.Fatalf("a task a chat works reads run %+v", one.Run)
	}
	running := factory.TaskRunning
	o.do(t, "santosh", "PATCH", "/v1/workstreams/"+ws+"/tasks/"+task, one.Rev, factory.TaskPatch{State: &running}, 200, nil)
	if o.h.taskTurnRunning(ws, task) {
		t.Fatal("Start began a second run beside the chat's turn")
	}
	close(turns.release)
	o.settle()
}

// E6. A chat's or a named agent's task that a person started runs in the
// task's own seat, and its run facts are filled like Afi's: a running task
// says whether a run is behind it, and everyone who can see the workstream
// reads its Working conversation.
func TestAChatDoersStartedRunIsReadLikeAfis(t *testing.T) {
	o := newWSOrg(t)
	ws, _ := chatsSharedWorkstream(t, o)
	chat := contractChat(t, o, ws, "")
	working := make(chan struct{})
	release := make(chan struct{})
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turn.Step(api.AgentEntryAgent, "Reading the pantry list.", "", false)
		close(working)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return AgentTurnEnd{}, nil
	})
	var made struct {
		Task factory.WorkstreamTask `json:"task"`
	}
	var raw json.RawMessage
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws+"/tasks", -1, factory.TaskCreate{Title: "Pantry list", Request: "List the pantries.",
		Brief:  &factory.TaskBrief{Goal: "The team knows every pantry", Deliverable: "A list in Files", Acceptance: []string{"Names every pantry", "Has addresses"}},
		DoneBy: factory.TaskDoneBy{Kind: factory.TaskByChat, ChatID: chat.ID, Name: "The draft"}}, 201, &raw)
	if json.Unmarshal(raw, &made) != nil || made.Task.ID == "" {
		_ = json.Unmarshal(raw, &made.Task)
	}
	if made.Task.DoneBy.Kind != factory.TaskByChat {
		t.Fatalf("the task is done by %+v", made.Task.DoneBy)
	}
	running := factory.TaskRunning
	o.do(t, "santosh", "PATCH", "/v1/workstreams/"+ws+"/tasks/"+made.Task.ID, made.Task.Rev, factory.TaskPatch{State: &running}, 200, nil)
	<-working
	var one factory.WorkstreamTask
	o.do(t, "mia", "GET", "/v1/workstreams/"+ws+"/tasks/"+made.Task.ID, -1, nil, 200, &one)
	if one.Run == nil || !one.Run.Live {
		t.Fatalf("a started chat task reads run %+v", one.Run)
	}
	var seen api.TaskWork
	o.do(t, "mia", "GET", "/v1/workstreams/"+ws+"/tasks/"+made.Task.ID+"/work", -1, nil, 200, &seen)
	if seen.State != api.AgentWorking || !hasLine(seen.Entries, "agent", "Reading the pantry list.") || seen.Chat != nil {
		t.Fatalf("someone who can see the workstream reads %+v", seen)
	}
	close(release)
	o.settle()
}

func hasLine(entries []api.AgentEntry, kind, text string) bool {
	for _, e := range entries {
		if e.Kind == kind && e.Text == text {
			return true
		}
	}
	return false
}
