package serve

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/live"
)

// taskWorkHeard is every task.work event who would be sent, oldest first.
func (o *wsOrg) taskWorkHeard(t *testing.T, who string) []api.TaskWorkEvent {
	t.Helper()
	events, _, err := live.Read(o.st.Root())
	if err != nil {
		t.Fatal(err)
	}
	var out []api.TaskWorkEvent
	for _, e := range events {
		if e.Kind != api.EventTaskWork {
			continue
		}
		r := httptest.NewRequest("GET", "/v1/events", nil)
		r.RemoteAddr = "192.0.2.1:1234"
		r.Header.Set("Authorization", "Bearer "+o.tokens[who])
		if sent, ok := o.h.liveForViewer(r, e); ok {
			var body api.TaskWorkEvent
			if err := json.Unmarshal(sent.Data, &body); err != nil {
				t.Fatal(err)
			}
			out = append(out, body)
		}
	}
	return out
}

// A TASK'S WORKING CONVERSATION IS SHARED, AND ITS OWNER OR STARTER STEERS IT
// (OWNER-DECISIONS 2026-11-17 §8). Before, a server task run "published no
// agent event at all": nobody could read what Afi was doing on a task. Now
// everyone who can see the workstream reads the run's lines live and later;
// the owner who started it steers it, the words reach the run and everyone
// reads them; someone who can see but neither owns nor started it has no
// steer; someone who cannot see the workstream hears nothing; and once the run
// has ended there is nothing to steer: the task it left failed offers its
// owner a new direction instead.
func TestATasksWorkingConversationIsSharedAndItsOwnerSteersIt(t *testing.T) {
	o := newWSOrg(t)
	_, _, pricing, _ := o.orgScene(t)
	ctx := context.Background()
	mia := &agentDoor{h: o.h, id: pricing.ID, asker: "mia"}
	line, err := mia.Work(ctx, "ws_task_create", json.RawMessage(`{"title":"Pricing copy","request":"Write the pricing page copy.","goal":"Visitors understand the three plans","deliverable":"The page copy in Files","acceptance":["Names all three plans","Under 200 words"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var made struct{ Task struct{ ID string } }
	_ = json.Unmarshal([]byte(line), &made)
	if _, err := mia.Work(ctx, "ws_task_update", json.RawMessage(`{"task":"`+made.Task.ID+`","state":"running"}`)); err != nil {
		t.Fatal(err)
	}
	task, _ := mia.task(ctx, made.Task.ID)
	ws, _, _ := o.st.Workstream(pricing.ID)
	path := "/v1/workstreams/" + pricing.ID + "/tasks/" + task.ID + "/work"

	steered := make(chan string, 1)
	working := make(chan struct{})
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turn.Step(api.AgentEntryAgent, "Drafting the headline first.", "", false)
		turn.Step(api.AgentEntryStep, "read the files", "ws_files", false)
		close(working)
		select {
		case words := <-turn.Steers:
			steered <- words
			turn.Step(api.AgentEntryAgent, "Using the shorter title.", "", false)
		case <-ctx.Done():
		}
		return AgentTurnEnd{}, nil
	})
	if err := o.h.runTaskTurn(ws, task, "mia", "Write the pricing page copy."); err != nil {
		t.Fatal(err)
	}

	<-working
	// santosh can see the workstream but neither owns the task nor started it.
	var seen api.TaskWork
	o.do(t, "santosh", "GET", path, -1, nil, 200, &seen)
	if seen.State != api.AgentWorking || seen.For != "mia" || seen.CanSteer || seen.Steerer {
		t.Fatalf("santosh reads %+v", seen)
	}
	o.do(t, "santosh", "POST", path+"/messages", -1, api.TaskSteerNew{Text: "make it longer"}, 403, nil)
	// abir cannot see the workstream at all.
	o.do(t, "abir", "GET", path, -1, nil, 404, nil)

	var mine api.TaskWork
	o.do(t, "mia", "GET", path, -1, nil, 200, &mine)
	if !mine.CanSteer || !mine.Steerer {
		t.Fatalf("the owner who started it cannot steer: %+v", mine)
	}
	o.do(t, "mia", "POST", path+"/messages", -1, api.TaskSteerNew{Text: "use the shorter title"}, 202, nil)
	if got := <-steered; got != "use the shorter title" {
		t.Fatalf("the run was handed %q", got)
	}
	o.settle()

	var after api.TaskWork
	o.do(t, "santosh", "GET", path, -1, nil, 200, &after)
	var lines []string
	for _, e := range after.Entries {
		lines = append(lines, e.Kind+":"+e.By+":"+e.Text)
	}
	want := []string{"note:mia:Started by mia", "agent::Drafting the headline first.", "step::read the files", "person:mia:use the shorter title", "agent::Using the shorter title."}
	if len(lines) != len(want) {
		t.Fatalf("santosh reads %q, want %q", lines, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("santosh reads %q, want %q", lines, want)
		}
	}
	if after.State != api.AgentIdle || after.CanSteer {
		t.Fatalf("after the run: %+v", after)
	}
	// The run ended without saying the task was done, so the task failed and
	// there is no run to steer: the owner's words would start the work again
	// with a new direction instead (TestACutOffTaskStartsAgainWithANewDirection).
	var owners api.TaskWork
	o.do(t, "mia", "GET", path, -1, nil, 200, &owners)
	if failed, _ := mia.task(ctx, made.Task.ID); failed.State != factory.TaskFailed || owners.CanSteer || !owners.CanDirect {
		t.Fatalf("after the run the task is %q and mia reads %+v", failed.State, owners)
	}

	// Everyone who can see it heard it live; whoever cannot heard nothing; and
	// nothing of it reached anyone's own conversation with Afi.
	if heard := o.taskWorkHeard(t, "santosh"); len(heard) < len(want)+2 {
		t.Fatalf("santosh heard %d task.work events", len(heard))
	}
	if heard := o.taskWorkHeard(t, "abir"); len(heard) != 0 {
		t.Fatalf("abir, who cannot see the workstream, heard %+v", heard)
	}
	var pane api.WorkstreamAgent
	o.do(t, "mia", "GET", "/v1/workstreams/"+pricing.ID+"/agent", -1, nil, 200, &pane)
	if len(pane.Entries) != 0 {
		t.Fatalf("the task run wrote into mia's own pane: %+v", pane.Entries)
	}
}

// A DONE TASK IS REVISED, NEVER REOPENED (org-space DESIGN §11.5). Before, the
// only way to change finished work was to send it back: the task left Done
// and everything after it waited again. Now the owner's words to a done Afi
// task start a revision run with them and the task stays done; a comment
// that asks for a change gets Afi's "Revise with this" under it, and taking it
// starts a revision with the comment's words; a comment that asks for nothing
// gets no offer.
func TestADoneTaskIsRevisedNotReopened(t *testing.T) {
	o := newWSOrg(t)
	_, _, pricing, _ := o.orgScene(t)
	afiAcceptsItsOwnWork(t, o, "mia", "/v1/workstreams/"+pricing.ID)
	ctx := context.Background()
	mia := &agentDoor{h: o.h, id: pricing.ID, asker: "mia"}
	line, err := mia.Work(ctx, "ws_task_create", json.RawMessage(`{"title":"Pricing copy","request":"Write the pricing page copy.","goal":"Visitors understand the three plans","deliverable":"The page copy in Files","acceptance":["Names all three plans","Under 200 words"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var made struct{ Task struct{ ID string } }
	_ = json.Unmarshal([]byte(line), &made)
	for _, state := range []string{`"running"`, `"done","handoff":"Wrote the pricing copy."`} {
		if _, err := mia.Work(ctx, "ws_task_update", json.RawMessage(`{"task":"`+made.Task.ID+`","state":`+state+`}`)); err != nil {
			t.Fatal(err)
		}
	}
	base := "/v1/workstreams/" + pricing.ID + "/tasks/" + made.Task.ID
	asked := make(chan string, 4)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		asked <- turn.Text
		turn.Step(api.AgentEntryAgent, "Revised.", "", false)
		return AgentTurnEnd{USD: 0.01}, nil
	})
	stillDone := func(when string) {
		t.Helper()
		task, _ := mia.task(ctx, made.Task.ID)
		if task.State != "done" {
			t.Fatalf("%s the task says %q, want done", when, task.State)
		}
	}

	var before api.TaskWork
	o.do(t, "mia", "GET", base+"/work", -1, nil, 200, &before)
	if !before.CanRevise || before.CanSteer {
		t.Fatalf("the owner of a done Afi task cannot revise it: %+v", before)
	}
	o.do(t, "mia", "POST", base+"/work/messages", -1, api.TaskSteerNew{Text: "make it shorter"}, 202, nil)
	if got := <-asked; !strings.Contains(got, "already done") || !strings.Contains(got, "make it shorter") {
		t.Fatalf("the revision run was asked %q", got)
	}
	o.settle()
	stillDone("after a revision")

	// A comment that asks for nothing gets no offer; one that asks gets Afi's.
	o.do(t, "mia", "POST", base+"/comment", -1, api.TaskComment{TaskNote: factory.TaskNote{Text: "Shipped this morning."}}, 201, nil)
	o.do(t, "mia", "POST", base+"/comment", -1, api.TaskComment{TaskNote: factory.TaskNote{Text: "Please add a short FAQ at the end."}}, 201, nil)
	var thread api.WorkstreamTaskEvents
	o.do(t, "mia", "GET", base+"/events", -1, nil, 200, &thread)
	var offers []factory.WorkstreamTaskEvent
	for _, e := range thread.Events {
		if e.Kind == factory.TaskEventOffer {
			offers = append(offers, e)
		}
	}
	if len(offers) != 1 || offers[0].Text != "Revise with this" || offers[0].By.Kind != factory.TaskByAfi {
		t.Fatalf("offers = %+v", offers)
	}
	o.do(t, "mia", "POST", base+"/comment", -1, api.TaskComment{Offer: &api.TaskOfferSet{Event: offers[0].ID, State: factory.OfferTaken}}, 200, nil)
	if got := <-asked; !strings.Contains(got, "already done") || !strings.Contains(got, "Please add a short FAQ at the end.") {
		t.Fatalf("taking the offer asked %q", got)
	}
	o.settle()
	stillDone("after taking the offer")

	var after api.TaskWork
	o.do(t, "mia", "GET", base+"/work", -1, nil, 200, &after)
	if after.USD < 0.019 || after.State != api.AgentIdle {
		t.Fatalf("after two revisions: %+v", after)
	}
}

// CUT-OFF WORK STARTS AGAIN WITH A NEW DIRECTION (Change direction). Before,
// words typed on an agent's task whose run was stopped or cut off answered 409
// idle: nothing was working to hear them. Now the owner's words start the work
// again with them as its direction, the way a Start does: the task says
// running once Afi took it, the run is told the words, and the conversation
// shows them first. Someone who may not steer it is refused and nothing
// changes; a start Afi cannot take keeps nothing and says why; a run that
// ended failed takes a direction too; and a task that never started, or one a
// person does, is still idle.
func TestACutOffTaskStartsAgainWithANewDirection(t *testing.T) {
	o, path := taskOrg(t, "edit")
	asked := make(chan AgentTurn, 4)
	release := make(chan struct{}, 4)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		asked <- turn
		select {
		case <-release:
		case <-ctx.Done():
		}
		return AgentTurnEnd{}, nil
	})
	lines := func(w api.TaskWork) []string {
		var out []string
		for _, e := range w.Entries {
			out = append(out, e.Kind+":"+e.By+":"+e.Text)
		}
		return out
	}
	published := func(task string, rev int) int {
		t.Helper()
		events, _, err := live.Read(o.st.Root())
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, e := range events {
			var body api.WorkstreamEvent
			if e.Kind == api.EventWorkstreamChanged && json.Unmarshal(e.Data, &body) == nil && body.Part == api.PartTasks && body.PartID == task && body.Rev == rev {
				n++
			}
		}
		return n
	}

	// santosh starts Afi on the notes, then stops it.
	afi := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	notes := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft the notes", Request: "Two paragraphs.", DoneBy: afi})
	var running, stopped api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+notes.ID, notes.Rev, map[string]any{"state": "running"}, 200, &running)
	<-asked
	o.do(t, "santosh", "PATCH", path+"/tasks/"+notes.ID, running.Rev, map[string]any{"state": "stopped"}, 200, &stopped)
	o.settle()
	work := path + "/tasks/" + notes.ID + "/work"

	// The owner reads that their words would start it again; abir, who edits
	// the workstream but neither owns the task nor started it, does not.
	var wire map[string]any
	o.do(t, "santosh", "GET", work, -1, nil, 200, &wire)
	if wire["can_direct"] != true || wire["can_steer"] != false || wire["can_revise"] != nil {
		t.Fatalf("the owner of a stopped Afi task reads %v", wire)
	}
	var before, theirs api.TaskWork
	o.do(t, "santosh", "GET", work, -1, nil, 200, &before)
	o.do(t, "abir", "GET", work, -1, nil, 200, &theirs)
	if theirs.CanDirect || theirs.Steerer {
		t.Fatalf("abir reads %+v", theirs)
	}
	unchanged := func(when string, seq int) {
		t.Helper()
		var now api.TaskWork
		o.do(t, "santosh", "GET", work, -1, nil, 200, &now)
		got := o.one(t, path, notes.ID)
		if got.State != factory.TaskStopped || got.Rev != stopped.Rev || now.Seq != seq || o.h.taskTurnRunning(got.WS, got.ID) {
			t.Fatalf("%s: the task is %q at rev %d (want %d), its conversation at seq %d (want %d)", when, got.State, got.Rev, stopped.Rev, now.Seq, seq)
		}
	}

	// abir's words are refused, and nothing changes.
	o.do(t, "abir", "POST", work+"/messages", -1, api.TaskSteerNew{Text: "make it longer"}, 403, nil)
	unchanged("after abir's words", before.Seq)

	// A start Afi cannot take keeps nothing, and the conversation says why.
	var pause api.ProjectAgentPause
	o.do(t, "santosh", "GET", path+"/agent-pause", -1, nil, 200, &pause)
	o.do(t, "santosh", "PUT", path+"/agent-pause", pause.Rev, map[string]bool{"paused": true}, 200, &pause)
	o.do(t, "santosh", "POST", work+"/messages", -1, api.TaskSteerNew{Text: "start with the dates"}, 409, nil)
	unchanged("after a start Afi could not take", before.Seq+2)
	var refused api.TaskWork
	o.do(t, "santosh", "GET", work, -1, nil, 200, &refused)
	if got := lines(refused); len(got) < 2 || got[len(got)-2] != "person:santosh:start with the dates" || got[len(got)-1] != "note::Afi could not start: "+errAgentPaused.Error() {
		t.Fatalf("after the refused start the conversation reads %q", got)
	}
	o.do(t, "santosh", "PUT", path+"/agent-pause", pause.Rev, map[string]bool{"paused": false}, 200, nil)

	// The owner's words start it again, with them as its direction.
	var answer api.TaskWork
	o.do(t, "santosh", "POST", work+"/messages", -1, api.TaskSteerNew{Text: "Use the shorter title"}, 202, &answer)
	turn := <-asked
	if want := "Draft the notes\n\nTwo paragraphs.\n\nsantosh gives a new direction: Use the shorter title\n\nGo on with this task from where it stopped, following this direction."; turn.Asker != "santosh" || !strings.HasPrefix(turn.Text, want) {
		t.Fatalf("Afi was asked %q by %q", turn.Text, turn.Asker)
	}
	if !slices.Contains(turn.LeashWords, "Use the shorter title") {
		t.Fatalf("the run may not follow an address in the words the person typed: %q", turn.LeashWords)
	}
	if got := o.one(t, path, notes.ID); got.State != factory.TaskRunning || got.Rev != stopped.Rev+1 || published(notes.ID, got.Rev) != 1 {
		t.Fatalf("the directed task is %q at rev %d (want %d), published %d times", got.State, got.Rev, stopped.Rev+1, published(notes.ID, got.Rev))
	}
	if answer.CanDirect || !answer.Steerer || !slices.Contains(lines(answer), "person:santosh:Use the shorter title") {
		t.Fatalf("the answer reads %+v", answer)
	}
	var directed api.TaskWork
	o.do(t, "santosh", "GET", work, -1, nil, 200, &directed)
	if got := lines(directed); len(got) < 2 || got[len(got)-2] != "person:santosh:Use the shorter title" || got[len(got)-1] != "note:santosh:Started by santosh" {
		t.Fatalf("the directed run's conversation reads %q", got)
	}

	// A run that ended failed takes a direction too.
	release <- struct{}{}
	o.settle()
	if got := o.one(t, path, notes.ID); got.State != factory.TaskFailed {
		t.Fatalf("the run that wrote nothing left the task %q", got.State)
	}
	var failed api.TaskWork
	o.do(t, "santosh", "GET", work, -1, nil, 200, &failed)
	if !failed.CanDirect || failed.CanRevise {
		t.Fatalf("the owner of a failed Afi task reads %+v", failed)
	}
	o.do(t, "santosh", "POST", work+"/messages", -1, api.TaskSteerNew{Text: "Try a list instead"}, 202, nil)
	if turn := <-asked; !strings.Contains(turn.Text, "santosh gives a new direction: Try a list instead") {
		t.Fatalf("Afi was asked %q", turn.Text)
	}
	release <- struct{}{}
	o.settle()

	// A task that never started is still idle, and so is one a person does.
	later := o.task(t, "santosh", path, api.TaskCreate{Title: "Pick the image", DoneBy: afi})
	sign := o.task(t, "santosh", path, api.TaskCreate{Title: "Sign the form", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "santosh"}})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+sign.ID, sign.Rev, map[string]any{"state": "stopped"}, 200, nil)
	for _, idle := range []api.WorkstreamTask{later, sign} {
		var read api.TaskWork
		o.do(t, "santosh", "GET", path+"/tasks/"+idle.ID+"/work", -1, nil, 200, &read)
		var answer map[string]string
		o.do(t, "santosh", "POST", path+"/tasks/"+idle.ID+"/work/messages", -1, api.TaskSteerNew{Text: "go on"}, 409, &answer)
		if read.CanDirect || answer["reason"] != "idle" {
			t.Fatalf("%s reads %+v and answers %v", idle.Title, read, answer)
		}
	}
}
