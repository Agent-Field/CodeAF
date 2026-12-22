package serve

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// reviewedAfiTask is a task santosh made for abir, done by Afi, whose run
// said done in santosh's shared project, so it waits for abir's review.
func reviewedAfiTask(t *testing.T, o *wsOrg, path string) api.WorkstreamTask {
	t.Helper()
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Write the recommendation", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi},
		Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir", Name: "abir"}})
	run := &agentDoor{h: o.h, id: path[len("/v1/workstreams/"):], asker: "abir", runTask: made.ID}
	if _, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+made.ID+`","state":"done","handoff":"Notion wins."}`)); err != nil {
		t.Fatal(err)
	}
	in := taskIn(t, o, path, made.ID)
	if in.Ask == nil || !factory.IsReviewAsk(*in.Ask) {
		t.Fatalf("not in review: %s %+v", in.State, in.Ask)
	}
	return in
}

// A STEWARD DOES NOT TAKE THE OWNER'S REVIEW BY TAKING THE TASK (review round
// 4 of PR 3170): santosh, who looks after the project, could not hand abir's
// review to himself, so he made himself the task's owner, by PATCH or by
// /transfer, and accepted Afi's work; or made it Everyone's. Each is refused
// 403 and the review stays abir's. abir still hands his task on.
func TestAStewardDoesNotTakeTheOwnersReviewByTakingTheTask(t *testing.T) {
	o, path := taskOrg(t, "edit")
	in := reviewedAfiTask(t, o, path)
	url := path + "/tasks/" + in.ID
	var refusal struct {
		Error string `json:"error"`
	}
	o.do(t, "santosh", "PATCH", url, in.Rev, map[string]any{"owner": factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "santosh"}}, 403, &refusal)
	if refusal.Error != factory.ErrReviewOwner {
		t.Fatalf("the steward's PATCH was refused in other words: %q", refusal.Error)
	}
	o.do(t, "santosh", "PATCH", url, in.Rev, map[string]any{"owner": factory.TaskOwner{Kind: factory.TaskOwnerEveryone}}, 403, nil)
	o.do(t, "santosh", "POST", url+"/transfer", in.Rev, map[string]string{"owner_id": "santosh"}, 403, nil)
	o.do(t, "santosh", "POST", url+"/answer", -1, api.TaskAnswer{Ask: in.Ask.ID, Option: factory.ReviewAccept}, 403, nil)
	if after := taskIn(t, o, path, in.ID); after.Owner.ID != "abir" || after.State != factory.TaskNeeds || after.Rev != in.Rev {
		t.Fatalf("after the steward's tries: owner %s, %s, rev %d", after.Owner.ID, after.State, after.Rev)
	}
	var handed api.WorkstreamTask
	o.do(t, "abir", "POST", url+"/transfer", in.Rev, map[string]string{"owner_id": "santosh"}, 200, &handed)
	if handed.Owner.ID != "santosh" || handed.Ask == nil || !factory.IsReviewAsk(*handed.Ask) {
		t.Fatalf("abir handed his task on: owner %s, ask %v", handed.Owner.ID, handed.Ask)
	}
}

// NOR BY MAKING HIMSELF ITS DOER (review round 4 of PR 3170): santosh
// changed the doer of abir's Afi task to himself, then ticked it. The change
// is refused 403; abir still changes it.
func TestAStewardDoesNotTakeReviewedAfiWorkOffAfi(t *testing.T) {
	o, path := taskOrg(t, "edit")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Write the recommendation", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi},
		Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir", Name: "abir"}})
	url := path + "/tasks/" + made.ID
	var refusal struct {
		Error string `json:"error"`
	}
	o.do(t, "santosh", "PATCH", url, made.Rev, map[string]any{"done_by": factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "santosh"}}, 403, &refusal)
	if refusal.Error != factory.ErrReviewedDoer {
		t.Fatalf("refused in other words: %q", refusal.Error)
	}
	o.do(t, "abir", "PATCH", url, made.Rev, map[string]any{"done_by": factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "santosh"}}, 200, nil)
}

// THE PLACE-TRANSFER DOOR DOES NOT REWRITE A REVIEW AS DONE (review round 4
// of PR 3170): santosh released abir's task in review and accepted it back,
// edited to done with no review, and it stood done. A task in review is not
// released; nor is one a server question waits on; a moved-in document that
// says abir's Afi work is done is refused to anyone but abir, and its
// questions are asked when they arrive.
func TestThePlaceTransferDoorDoesNotRewriteAReviewAsDone(t *testing.T) {
	o, path := taskOrg(t, "edit")
	in := reviewedAfiTask(t, o, path)
	tp := path + "/tasks/" + in.ID + "/place-transfer"
	var refusal struct {
		Error string `json:"error"`
	}
	o.do(t, "santosh", "POST", tp, -1, map[string]any{"action": "release", "rev": in.Rev, "token": "rel_1", "person": "santosh"}, 403, &refusal)
	if refusal.Error != factory.ErrInReview {
		t.Fatalf("release refused in other words: %q", refusal.Error)
	}
	if after := taskIn(t, o, path, in.ID); after.Rev != in.Rev || after.Ask == nil {
		t.Fatalf("after the refused release: rev %d, ask %v", after.Rev, after.Ask)
	}

	// A can't-do question stays where its answer acts.
	stuck := o.task(t, "santosh", path, api.TaskCreate{Title: "Fetch the numbers", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	run := &agentDoor{h: o.h, id: path[len("/v1/workstreams/"):], asker: "santosh", runTask: stuck.ID}
	for _, step := range []string{`"state":"running"`, `"state":"failed","state_reason":"I can't open the dashboard. If someone pastes the numbers, I can use them."`} {
		if _, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+stuck.ID+`",`+step+`}`)); err != nil {
			t.Fatal(err)
		}
	}
	stuck = taskIn(t, o, path, stuck.ID)
	if stuck.Ask == nil || !factory.IsCantDoAsk(*stuck.Ask) {
		t.Fatalf("no can't-do question: %+v", stuck.Ask)
	}
	o.do(t, "santosh", "POST", path+"/tasks/"+stuck.ID+"/place-transfer", -1,
		map[string]any{"action": "release", "rev": stuck.Rev, "token": "rel_2", "person": "santosh"}, 403, &refusal)
	if refusal.Error != factory.ErrMovedServerAsk {
		t.Fatalf("release with the server's question open refused in other words: %q", refusal.Error)
	}

	// A document that says abir's Afi work is done.
	forged := map[string]any{"id": "tk_moved", "title": "Write it", "rev": 2, "state": "done",
		"owner": map[string]string{"kind": "person", "id": "abir"}, "done_by": map[string]string{"kind": "afi"}}
	move := func(who, token string, task map[string]any, status int) {
		t.Helper()
		for _, action := range []string{"prepare", "accept"} {
			o.do(t, who, "POST", path+"/tasks/"+task["id"].(string)+"/place-transfer", -1,
				map[string]any{"action": action, "rev": 2, "token": token, "person": who, "payload": map[string]any{"task": task}}, status, &refusal)
		}
	}
	move("santosh", "acc_1", forged, 403)
	if refusal.Error != factory.ErrMovedReviewedDone {
		t.Fatalf("the forged done refused in other words: %q", refusal.Error)
	}
	o.do(t, "santosh", "GET", path+"/tasks/tk_moved", -1, nil, 404, nil)

	// santosh's own done Afi work moves in, and its questions are asked now.
	own := map[string]any{"id": "tk_own", "title": "Write it", "rev": 2, "state": "needs",
		"owner": map[string]string{"kind": "person", "id": "santosh"}, "done_by": map[string]string{"kind": "afi"},
		"ask": map[string]any{"id": "ask_q", "title": "Which?", "asked_at": "2020-01-01T00:00:00Z", "options": []map[string]string{{"id": "a", "label": "A"}}}}
	move("santosh", "acc_2", own, 200)
	got := taskIn(t, o, path, "tk_own")
	if got.Ask == nil || got.Ask.AskedAt == "2020-01-01T00:00:00Z" {
		t.Fatalf("a moved question keeps the time its document says: %+v", got.Ask)
	}
	if at, err := time.Parse(time.RFC3339Nano, got.Ask.AskedAt); err != nil || at.Year() < 2026 {
		t.Fatalf("a moved question's time: %q (%v)", got.Ask.AskedAt, err)
	}
}

// AN AUTOMATION'S RUN IS ONE THE AUTOMATION MADE (review round 4 of PR 3170):
// abir made a task for santosh that said it came from an order, and Afi's
// done on it stood with no review. Now it waits for santosh's review; a
// client never says its task came from one of the server's orders; and a
// desk order's run its owner made still stands done, as it always has.
func TestATaskThatSaysItCameFromAnOrderIsStillReviewed(t *testing.T) {
	o, path := taskOrg(t, "edit")
	afi := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	santosh := &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "santosh", Name: "santosh"}
	o.do(t, "abir", "POST", path+"/tasks", -1, api.TaskCreate{Title: "Run", DoneBy: afi, Owner: santosh,
		CameFrom: &factory.TaskCameFrom{Kind: factory.TaskByOrder, OrderID: factory.ServerOrderPrefix + "x", Run: 1}}, 422, nil)
	desk := &factory.TaskCameFrom{Kind: factory.TaskByOrder, OrderID: "a1b2", Run: 1}
	done := func(id string) api.WorkstreamTask {
		t.Helper()
		run := &agentDoor{h: o.h, id: path[len("/v1/workstreams/"):], asker: "santosh", runTask: id}
		if _, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+id+`","state":"done","handoff":"Done."}`)); err != nil {
			t.Fatal(err)
		}
		return taskIn(t, o, path, id)
	}
	bobs := o.task(t, "abir", path, api.TaskCreate{Title: "Run", DoneBy: afi, Owner: santosh, CameFrom: desk})
	if got := done(bobs.ID); got.State != factory.TaskNeeds || got.Ask == nil || !factory.IsReviewAsk(*got.Ask) {
		t.Fatalf("abir's word that it came from an order skipped santosh's review: %s, %+v", got.State, got.Ask)
	}
	mine := o.task(t, "santosh", path, api.TaskCreate{Title: "Run", DoneBy: afi, Owner: santosh, CameFrom: desk})
	if got := done(mine.ID); got.State != factory.TaskDone {
		t.Fatalf("santosh's own desk order's run: %s", got.State)
	}
}
