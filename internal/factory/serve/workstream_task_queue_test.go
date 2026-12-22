package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// AT MOST THREE RUNS AT ONCE IN A WORKSTREAM, AND A FAIR QUEUE (owner
// decisions 2026-11-17 §10; DESIGN §12 L6 acceptance 1). Eight independent
// Afi tasks are started at once: three run, the other five wait with their
// places 1 to 5, each starts as a place frees, and all eight finish. A
// second workstream's task starts at once beside them, Stop takes a waiting
// task out of the queue, and Start on a waiting task is not a second start.
func TestEightStartsRunThreeAtATimeAndTheRestWaitTheirTurn(t *testing.T) {
	o, path := taskOrg(t, "edit")
	afiAcceptsItsOwnWork(t, o, "santosh", path)
	afi := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	var mu sync.Mutex
	release := map[string]chan struct{}{}
	began := []string{}
	gate := func(title string) chan struct{} {
		mu.Lock()
		defer mu.Unlock()
		if release[title] == nil {
			release[title] = make(chan struct{})
		}
		return release[title]
	}
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		mu.Lock()
		began = append(began, turn.Task.Title)
		mu.Unlock()
		select {
		case <-gate(turn.Task.Title):
		case <-ctx.Done():
			return AgentTurnEnd{}, ctx.Err()
		}
		_, err := turn.Door.(workDoor).Work(ctx, "ws_task_update", json.RawMessage(`{"task":"`+turn.Task.ID+`","state":"done","handoff":"Did the task."}`))
		return AgentTurnEnd{}, err
	})
	var ids []string
	for i := 1; i <= 8; i++ {
		tk := o.task(t, "santosh", path, api.TaskCreate{Title: fmt.Sprintf("Piece %d", i), DoneBy: afi})
		o.do(t, "santosh", "PATCH", path+"/tasks/"+tk.ID, tk.Rev, map[string]any{"state": "running"}, 200, nil)
		ids = append(ids, tk.ID)
	}
	places := func() (live, waiting []string) {
		for _, tk := range o.tasks(t, "santosh", path) {
			if tk.State != factory.TaskRunning {
				continue
			}
			if tk.Queue != nil {
				waiting = append(waiting, fmt.Sprintf("%s:%d", tk.Title, tk.Queue.Place))
			} else if tk.Run != nil && tk.Run.Live {
				live = append(live, tk.Title)
			}
		}
		return live, waiting
	}
	live, waiting := places()
	if strings.Join(live, ",") != "Piece 1,Piece 2,Piece 3" || strings.Join(waiting, ",") != "Piece 4:1,Piece 5:2,Piece 6:3,Piece 7:4,Piece 8:5" {
		t.Fatalf("running %v, waiting %v", live, waiting)
	}
	// Start on a waiting task is not a second start, and the sweep leaves it.
	o.h.sweepTaskRuns()
	if _, w := places(); len(w) != 5 {
		t.Fatalf("the sweep touched waiting tasks: %v", w)
	}

	// Another workstream's task does not wait behind this one's queue.
	other := o.create(t, "santosh", api.WorkstreamNew{Name: "Billing"})
	solo := o.task(t, "santosh", "/v1/workstreams/"+other.ID, api.TaskCreate{Title: "Solo", DoneBy: afi})
	o.do(t, "santosh", "PATCH", "/v1/workstreams/"+other.ID+"/tasks/"+solo.ID, solo.Rev, map[string]any{"state": "running"}, 200, nil)
	if got := o.one(t, "/v1/workstreams/"+other.ID, solo.ID); got.Queue != nil || got.Run == nil || !got.Run.Live {
		t.Fatalf("a second workstream's task waited: %+v %+v", got.Queue, got.Run)
	}

	// Stop on a waiting task takes it out of the queue; the places close up.
	eight := o.one(t, path, ids[7])
	o.do(t, "santosh", "PATCH", path+"/tasks/"+ids[7], eight.Rev, map[string]any{"state": "stopped"}, 200, nil)
	if _, w := places(); strings.Join(w, ",") != "Piece 4:1,Piece 5:2,Piece 6:3,Piece 7:4" {
		t.Fatalf("after a stop, waiting %v", w)
	}

	// A place frees: the first waiting task takes it.
	close(gate("Piece 1"))
	waitFor(t, func() bool { l, _ := places(); return strings.Contains(strings.Join(l, ","), "Piece 4") })
	if _, w := places(); strings.Join(w, ",") != "Piece 5:1,Piece 6:2,Piece 7:3" {
		t.Fatalf("after one finished, waiting %v", w)
	}
	for i := 2; i <= 7; i++ {
		close(gate(fmt.Sprintf("Piece %d", i)))
	}
	close(gate("Solo"))
	waitFor(t, func() bool {
		for _, id := range ids[:7] {
			if o.one(t, path, id).State != factory.TaskDone {
				return false
			}
		}
		return true
	})
	o.settle()
	mu.Lock()
	defer mu.Unlock()
	if strings.Count(strings.Join(began, ","), "Piece 8") != 0 || len(began) != 8 {
		t.Fatalf("runs began: %v", began)
	}
}

// A FREE PLACE GOES TO THE WORKSTREAM THAT WAITED LONGEST FOR ONE (DESIGN §12
// L6 acceptance 4): with the organization full, a second workstream's one
// waiting task starts before the first workstream's next.
func TestAFreePlaceGoesRoundTheWorkstreams(t *testing.T) {
	d := &agentDesk{tasks: map[taskRunKey]context.CancelFunc{}}
	for i := range taskRunsPerOrg {
		ws := "big"
		if i >= 2 {
			ws = fmt.Sprintf("w%d", i)
		}
		d.tasks[taskRunKey{ws, fmt.Sprint(i)}] = func() {}
		d.servedLocked(ws)
	}
	for i := range 5 {
		d.enqueueLocked(pendingRun{key: taskRunKey{"big", fmt.Sprintf("q%d", i)}})
	}
	d.enqueueLocked(pendingRun{key: taskRunKey{"small", "s"}})
	if d.nextLocked() != -1 {
		t.Fatal("a run started over the organization's limit")
	}
	delete(d.tasks, taskRunKey{"w2", "2"})
	if i := d.nextLocked(); i < 0 || d.queue[i].key.ws != "small" {
		t.Fatalf("the free place went to %+v", d.queue[i])
	}
	if d.placeLocked(taskRunKey{"big", "q2"}) != 3 || d.placeLocked(taskRunKey{"small", "s"}) != 1 {
		t.Fatal("places count inside each workstream")
	}
}

// A TASK WAITING FOR ITS PLACE WHEN THE SERVER RESTARTS WAITS AGAIN: it was
// never working, so it is neither Interrupted nor resumed, and it is asked
// what it was asked.
func TestATaskWaitingForItsPlaceWaitsAgainAfterARestart(t *testing.T) {
	o, path := taskOrg(t, "edit")
	afiAcceptsItsOwnWork(t, o, "santosh", path)
	wsID := strings.TrimPrefix(path, "/v1/workstreams/")
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) { return AgentTurnEnd{}, nil })
	tk := o.task(t, "santosh", path, api.TaskCreate{Title: "Waiting", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	setRunningByAgent(t, o, wsID, tk.ID)
	if err := o.st.PutTaskRun(store.TaskRun{WS: wsID, Task: tk.ID, Owner: "srv_gone", Starter: "abir", Started: o.now.Format(time.RFC3339Nano),
		Beat: o.now.Format(time.RFC3339Nano), Words: "Waiting\n\nAs asked.", Queued: true}); err != nil {
		t.Fatal(err)
	}
	o.h.Close()
	o.now = o.now.Add(time.Second)
	var asked AgentTurn
	cfg := o.cfg
	cfg.WorkstreamAgent = func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		asked = turn
		_, err := turn.Door.(workDoor).Work(ctx, "ws_task_update", json.RawMessage(`{"task":"`+turn.Task.ID+`","state":"done","handoff":"Did the task."}`))
		return AgentTurnEnd{}, err
	}
	o.h = New(o.seam, cfg)
	t.Cleanup(o.h.Close)
	o.now = o.now.Add(taskRestartSettle)
	o.h.sweepTaskRuns()
	o.settle()
	if got := o.one(t, path, tk.ID); got.State != factory.TaskDone || o.threadSays(t, path, tk.ID, "Interrupted") {
		t.Fatalf("a waiting task after a restart: %+v", got)
	}
	if asked.Asker != "abir" || !strings.HasPrefix(asked.Text, "Waiting\n\nAs asked.") {
		t.Fatalf("it was asked %+v", asked)
	}
}

// AN ANSWERED RUN WAITING FOR ITS PLACE IS STILL AN ANSWERED RUN AFTER A
// RESTART (L6 #2750 note on D1 #2767). Afi wrote a draft and asked; the answer
// started a run that had to queue, and the server restarted before it got its
// place. The run the restart queued again only replies, as an answered run
// does, so it is judged on the draft the asking run wrote: Done, never Failed.
// The lease is what carries "answered" across the restart.
func TestAnAnsweredRunWaitingForItsPlaceKeepsItsAnswerAcrossARestart(t *testing.T) {
	o, path := taskOrg(t, "edit")
	afiAcceptsItsOwnWork(t, o, "santosh", path)
	wsID := strings.TrimPrefix(path, "/v1/workstreams/")
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		d := turn.Door.(workDoor)
		if _, err := d.Work(ctx, "ws_file_create", json.RawMessage(`{"name":"Notes","markdown":"# Notes\n\nA draft."}`)); err != nil {
			return AgentTurnEnd{}, err
		}
		_, err := d.Work(ctx, "ws_task_update", json.RawMessage(`{"task":"`+turn.Task.ID+`","ask":{"title":"Keep the draft?","options":[{"label":"Keep"},{"label":"Hold"}]}}`))
		return AgentTurnEnd{}, err
	})
	tk := o.task(t, "santosh", path, api.TaskCreate{Title: "Release notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+tk.ID, tk.Rev, map[string]any{"state": "running"}, 200, nil)
	o.settle()
	if got := o.one(t, path, tk.ID); got.State != factory.TaskNeeds {
		t.Fatalf("the asking run left %+v", got)
	}
	// The answer's run queued, then the server went away before it ran.
	setRunningByAgent(t, o, wsID, tk.ID)
	if err := o.st.PutTaskRun(store.TaskRun{WS: wsID, Task: tk.ID, Owner: "srv_gone", Starter: "santosh", Started: o.now.Format(time.RFC3339Nano),
		Beat: o.now.Format(time.RFC3339Nano), Words: "Keep", Queued: true, Answered: true}); err != nil {
		t.Fatal(err)
	}
	if l, ok, err := o.st.TaskRunOf(wsID, tk.ID); err != nil || !ok || !l.Answered {
		t.Fatalf("the lease did not keep answered: %+v %v %v", l, ok, err)
	}
	o.h.Close()
	o.now = o.now.Add(time.Second)
	cfg := o.cfg
	cfg.WorkstreamAgent = func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		_, err := turn.Door.(workDoor).Work(ctx, "ws_task_comment", json.RawMessage(`{"task":"`+turn.Task.ID+`","text":"Kept the draft, as answered."}`))
		return AgentTurnEnd{}, err
	}
	o.h = New(o.seam, cfg)
	t.Cleanup(o.h.Close)
	o.now = o.now.Add(taskRestartSettle)
	o.h.sweepTaskRuns()
	o.settle()
	if got := o.one(t, path, tk.ID); got.State != factory.TaskDone {
		t.Fatalf("an answered run queued across a restart ended %q (%q)", got.State, got.StateReason)
	}
}
