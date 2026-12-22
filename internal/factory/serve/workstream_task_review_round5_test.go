package serve

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// abirsAfiTask is a task santosh made for abir, done by Afi, in santosh's
// shared project, where Afi's work waits for abir's review.
func abirsAfiTask(t *testing.T, o *wsOrg, path string) api.WorkstreamTask {
	t.Helper()
	return o.task(t, "santosh", path, api.TaskCreate{Title: "Write the recommendation", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi},
		Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir", Name: "abir"}})
}

// moveBack releases the task id as who and accepts the document, as edit
// leaves it, back into the same project; status is the prepare's, and the
// accept's when the prepare is kept.
func moveBack(t *testing.T, o *wsOrg, path, who, id string, rev int, edit func(m map[string]any), status int) string {
	t.Helper()
	tp := path + "/tasks/" + id + "/place-transfer"
	var rel struct {
		Payload map[string]any `json:"payload"`
	}
	o.do(t, who, "POST", tp, -1, map[string]any{"action": "release", "rev": rev, "token": "rel_" + id, "person": who}, 200, &rel)
	task := rel.Payload["task"].(map[string]any)
	edit(task)
	var refusal struct {
		Error string `json:"error"`
	}
	o.do(t, who, "POST", tp, -1, map[string]any{"action": "prepare", "rev": rev, "token": "acc_" + id, "person": who,
		"payload": map[string]any{"task": task}}, status, &refusal)
	if status == 200 {
		o.do(t, who, "POST", tp, -1, map[string]any{"action": "accept", "rev": rev, "token": "acc_" + id, "person": who,
			"payload": map[string]any{"task": task}}, status, &refusal)
	}
	return refusal.Error
}

// A MOVE IS NOT A REWRITE OF WHY THE TASK IS REVIEWED (review round 5 of PR
// 3170): santosh, who looks after the project, released abir's Afi task and
// accepted it back saying it came from an automation abir made, and ticked
// it, or Afi's done stood; or saying santosh did it, and ticked it. Now the
// task arrives as it left: where it came from and who made it are the
// server's, and a changed doer is refused.
func TestAPlaceTransferDoesNotRewriteWhyATaskIsReviewed(t *testing.T) {
	o, path := taskOrg(t, "edit")
	made := abirsAfiTask(t, o, path)
	moveBack(t, o, path, "santosh", made.ID, made.Rev, func(m map[string]any) {
		m["came_from"] = map[string]any{"kind": "order", "order_id": "a1b2", "run": 1}
		m["created_by"] = map[string]any{"id": "abir", "name": "abir"}
	}, 200)
	got := taskIn(t, o, path, made.ID)
	if got.CameFrom.Kind == factory.TaskByOrder || got.CreatedBy.ID != "santosh" {
		t.Fatalf("the document's word was kept: came from %+v, made by %+v", got.CameFrom, got.CreatedBy)
	}
	var refusal struct {
		Error string `json:"error"`
	}
	o.do(t, "santosh", "PATCH", path+"/tasks/"+made.ID, got.Rev, map[string]any{"state": factory.TaskDone}, 403, &refusal)
	if refusal.Error != factory.ErrReviewedDone {
		t.Fatalf("santosh's done refused in other words: %q", refusal.Error)
	}
	run := &agentDoor{h: o.h, id: path[len("/v1/workstreams/"):], asker: "abir", runTask: made.ID}
	if _, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+made.ID+`","state":"done","handoff":"Notion wins."}`)); err != nil {
		t.Fatal(err)
	}
	if after := taskIn(t, o, path, made.ID); after.State != factory.TaskNeeds || after.Ask == nil || !factory.IsReviewAsk(*after.Ask) {
		t.Fatalf("Afi's done skipped abir's review: %s, %+v", after.State, after.Ask)
	}

	other := abirsAfiTask(t, o, path)
	if err := moveBack(t, o, path, "santosh", other.ID, other.Rev, func(m map[string]any) {
		m["done_by"] = map[string]any{"kind": "person", "id": "santosh", "name": "santosh"}
	}, 403); err != factory.ErrMovedDoer {
		t.Fatalf("the changed doer refused in other words: %q", err)
	}
}

// NOR DOES A MOVE BETWEEN PROJECTS LAUNDER THE REVIEW (review round 5 of PR
// 3170): santosh moved abir's Afi task into a project only he was in, where
// nothing is reviewed, it became done there, and he moved it back done. Now
// he may not move it where abir would not review it, nor move in done
// reviewed work; a task in review stays; abir still moves his own task.
func TestMoveToDoesNotLaunderTheReview(t *testing.T) {
	o, path := taskOrg(t, "edit")
	solo := o.create(t, "santosh", api.WorkstreamNew{Name: "Solo"})
	made := abirsAfiTask(t, o, path)
	url := path + "/tasks/" + made.ID
	var refusal struct {
		Error string `json:"error"`
	}
	o.do(t, "santosh", "PATCH", url, made.Rev, map[string]any{"move_to": solo.ID}, 403, &refusal)
	if refusal.Error != factory.ErrMovedOutOfReview {
		t.Fatalf("the move refused in other words: %q", refusal.Error)
	}
	if after := taskIn(t, o, path, made.ID); after.WS != path[len("/v1/workstreams/"):] || after.Rev != made.Rev {
		t.Fatalf("after the refused move: ws %s, rev %d", after.WS, after.Rev)
	}

	shared := o.create(t, "santosh", api.WorkstreamNew{Name: "Shared"})
	edit := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+shared.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &edit}, 200, nil)
	in := reviewedAfiTask(t, o, path)
	o.do(t, "abir", "PATCH", path+"/tasks/"+in.ID, in.Rev, map[string]any{"move_to": shared.ID}, 403, &refusal)
	if refusal.Error != factory.ErrInReview {
		t.Fatalf("the owner's move in review refused in other words: %q", refusal.Error)
	}

	// Afi's work abir accepted does not arrive done from santosh in another
	// project that reviews it; santosh's own task moves where he likes; abir
	// moves his own.
	var accepted api.WorkstreamTask
	o.do(t, "abir", "POST", path+"/tasks/"+in.ID+"/answer", -1, api.TaskAnswer{Ask: in.Ask.ID, Option: factory.ReviewAccept}, 200, &accepted)
	accepted = taskIn(t, o, path, in.ID)
	if accepted.State != factory.TaskDone {
		t.Fatalf("abir's Accept: %s", accepted.State)
	}
	o.do(t, "santosh", "PATCH", path+"/tasks/"+in.ID, accepted.Rev, map[string]any{"move_to": shared.ID}, 403, &refusal)
	if refusal.Error != factory.ErrMovedReviewedDone {
		t.Fatalf("the done move refused in other words: %q", refusal.Error)
	}
	own := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+own.ID, own.Rev, map[string]any{"move_to": solo.ID}, 200, nil)
	o.do(t, "abir", "PATCH", url, made.Rev, map[string]any{"move_to": shared.ID}, 200, nil)
	o.do(t, "abir", "PATCH", path+"/tasks/"+in.ID, accepted.Rev, map[string]any{"move_to": shared.ID}, 200, nil)
}

// A REVIEW IS NOT PASSED ON FOR ACCEPTANCE (review round 5 of PR 3170):
// santosh removed abir from the project, or lowered him to view, was handed
// abir's open review with the task, and accepted Afi's work. Now the review
// ends as Take it over: the task is santosh's to do himself, in Up next.
func TestLosingTheOwnerEndsTheirReviewAsTakeItOver(t *testing.T) {
	for name, shares := range map[string][]factory.Share{
		"removed":         {},
		"lowered to view": {{Kind: "person", ID: "abir", Role: "view"}},
	} {
		t.Run(name, func(t *testing.T) {
			o, path := taskOrg(t, "edit")
			in := reviewedAfiTask(t, o, path)
			o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
			got := taskIn(t, o, path, in.ID)
			if got.Owner.ID != "santosh" || got.State != factory.TaskUpNext || factory.InReview(got) ||
				got.DoneBy.Kind != factory.TaskByPerson || got.DoneBy.ID != "santosh" {
				t.Fatalf("after abir lost edit: owner %s, %s, doer %s/%s, ask %v", got.Owner.ID, got.State, got.DoneBy.Kind, got.DoneBy.ID, got.Ask)
			}
			o.do(t, "santosh", "POST", path+"/tasks/"+in.ID+"/answer", -1, api.TaskAnswer{Ask: in.Ask.ID, Option: factory.ReviewAccept}, 409, nil)
			if after := taskIn(t, o, path, in.ID); after.State == factory.TaskDone {
				t.Fatalf("santosh accepted the review abir lost")
			}
		})
	}
}

// AN ANSWER IS MADE ON THE TASK AS READ (review round 5 of PR 3170): the
// answer was worked out on the task read before its write and then kept over
// whatever changed between, so a change racing an Accept was lost. Now the
// answer is refused 409, and the change stands.
func TestAnAnswerDoesNotOverwriteAChangeMadeSinceItsRead(t *testing.T) {
	o, path := taskOrg(t, "edit")
	in := reviewedAfiTask(t, o, path)
	ws := path[len("/v1/workstreams/"):]
	before := o.h.config.Now
	clock := func() time.Time {
		if before != nil {
			return before()
		}
		return time.Now()
	}
	raced := false
	o.h.config.Now = func() time.Time {
		pc := make([]uintptr, 4)
		frames := runtime.CallersFrames(pc[:runtime.Callers(2, pc)])
		for f, more := frames.Next(); ; f, more = frames.Next() {
			if strings.HasSuffix(f.Function, ".answerWorkstreamTask") && !raced {
				raced = true
				// Between the answer's read and its write, the task changes.
				if err := o.st.EditWorkstreamTasks(func(tw store.TaskWrite) error {
					all, err := tw.Tasks(ws)
					if err != nil {
						return err
					}
					for _, k := range all {
						if k.ID == in.ID {
							k.Title, k.Rev = "Renamed meanwhile", k.Rev+1
							return tw.Put(k, k.Rev-1)
						}
					}
					return store.ErrTaskGone
				}); err != nil {
					t.Error(err)
				}
			}
			if !more {
				break
			}
		}
		return clock()
	}
	t.Cleanup(func() { o.h.config.Now = before })
	o.do(t, "abir", "POST", path+"/tasks/"+in.ID+"/answer", -1, api.TaskAnswer{Ask: in.Ask.ID, Option: factory.ReviewAccept}, 409, nil)
	if !raced {
		t.Fatal("the change never raced the answer")
	}
	if got := taskIn(t, o, path, in.ID); got.Title != "Renamed meanwhile" || got.State == factory.TaskDone {
		t.Fatalf("the change made meanwhile was lost: %q, %s", got.Title, got.State)
	}
}
