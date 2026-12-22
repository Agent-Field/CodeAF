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

// moveAt releases the task id from path as who at rev and accepts the
// payload, as edit leaves it, into the project at into, at accRev (the desk
// accepts at the next revision); status is the prepare's, and the accept's
// when the prepare is kept. It answers the refusal's words.
func moveAt(t *testing.T, o *wsOrg, path, into, who, id string, rev, accRev int, edit func(task map[string]any, payload map[string]any), status int) string {
	t.Helper()
	var rel struct {
		Payload map[string]any `json:"payload"`
	}
	o.do(t, who, "POST", path+"/tasks/"+id+"/place-transfer", -1, map[string]any{"action": "release", "rev": rev, "token": "rel_" + id, "person": who}, 200, &rel)
	task := rel.Payload["task"].(map[string]any)
	task["rev"] = accRev
	edit(task, rel.Payload)
	return arrive(t, o, into, who, id, accRev, rel.Payload, status)
}

// arrive prepares and accepts payload into the project at into, as who.
func arrive(t *testing.T, o *wsOrg, into, who, id string, rev int, payload map[string]any, status int) string {
	t.Helper()
	tp := into + "/tasks/" + id + "/place-transfer"
	var refusal struct {
		Error string `json:"error"`
	}
	o.do(t, who, "POST", tp, -1, map[string]any{"action": "prepare", "rev": rev, "token": "acc_" + id, "person": who, "payload": payload}, status, &refusal)
	if status == 200 {
		o.do(t, who, "POST", tp, -1, map[string]any{"action": "accept", "rev": rev, "token": "acc_" + id, "person": who, "payload": payload}, status, &refusal)
	}
	return refusal.Error
}

func keepAsIs(map[string]any, map[string]any) {}

// NOR AT ANOTHER REVISION (review round 6 of PR 3170): santosh released abir's
// Afi task and accepted it back at another revision, which found no record
// of it, so it arrived done by abir, or done by an agent, with no review.
// Now the record is found by the task alone: the move is refused, and an
// honest round trip at the next revision, as the desk makes one, still
// arrives, keeping who made it.
func TestAMoveAtAnotherRevisionStillArrivesAsItLeft(t *testing.T) {
	o, path := taskOrg(t, "edit")
	for name, doer := range map[string]map[string]any{
		"done by abir":     {"kind": "person", "id": "abir", "name": "abir"},
		"done by an agent": {"kind": "agent", "agent_id": "ag_x", "name": "Helper"},
	} {
		made := abirsAfiTask(t, o, path)
		err := moveAt(t, o, path, path, "santosh", made.ID, made.Rev, made.Rev+7, func(m map[string]any, _ map[string]any) {
			m["done_by"] = doer
			m["state"] = factory.TaskDone
			m["done_at"] = "2026-12-22T00:00:00Z"
		}, 403)
		if err != factory.ErrMovedDoer {
			t.Fatalf("%s at another revision: %q", name, err)
		}
	}

	// abir's own task, made by abir: santosh's honest round trip keeps who
	// made it; santosh's own arrives as he sends it.
	own := o.task(t, "abir", path, api.TaskCreate{Title: "Compare the tools", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	moveAt(t, o, path, path, "santosh", own.ID, own.Rev, own.Rev+1, keepAsIs, 200)
	got := taskIn(t, o, path, own.ID)
	if got.CreatedBy.ID != "abir" || got.Owner.ID != "abir" || got.DoneBy.Kind != factory.TaskByAfi || got.Rev != own.Rev+2 {
		t.Fatalf("santosh's round trip: made by %s, owner %s, doer %s, rev %d", got.CreatedBy.ID, got.Owner.ID, got.DoneBy.Kind, got.Rev)
	}
	mine := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft the notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	moveAt(t, o, path, path, "santosh", mine.ID, mine.Rev, mine.Rev+1, func(m map[string]any, _ map[string]any) {
		m["done_by"] = map[string]any{"kind": "person", "id": "santosh", "name": "santosh"}
	}, 200)
	if after := taskIn(t, o, path, mine.ID); after.DoneBy.Kind != factory.TaskByPerson || after.DoneBy.ID != "santosh" {
		t.Fatalf("santosh's own round trip: doer %+v", after.DoneBy)
	}
}

// ON ONE SERVER, ONLY A RELEASED TASK ARRIVES (review round 6 of PR 3170):
// santosh copied abir's Afi task, still in review in the shared project, done
// into a project only he was in, with no release. Now a task this server
// still holds, even deleted for Undo, does not arrive elsewhere; and one
// released by santosh arrives only where abir reviews it.
func TestOnOneServerOnlyAReleasedTaskArrives(t *testing.T) {
	o, path := taskOrg(t, "edit")
	solo := "/v1/workstreams/" + o.create(t, "santosh", api.WorkstreamNew{Name: "Solo"}).ID
	copyOf := func(id string) map[string]any {
		var doc map[string]any
		o.do(t, "santosh", "GET", path+"/tasks/"+id, -1, nil, 200, &doc)
		delete(doc, "ask")
		delete(doc, "asks")
		doc["state"], doc["done_at"] = factory.TaskDone, "2026-12-22T00:00:00Z"
		return doc
	}
	in := reviewedAfiTask(t, o, path)
	if err := arrive(t, o, solo, "santosh", in.ID, in.Rev, map[string]any{"task": copyOf(in.ID)}, 403); err != factory.ErrMovedStillHere {
		t.Fatalf("the copy of a task in review: %q", err)
	}
	if got := taskIn(t, o, path, in.ID); !factory.InReview(got) {
		t.Fatalf("the review ended: %s", got.State)
	}

	gone := abirsAfiTask(t, o, path)
	doc := copyOf(gone.ID)
	o.do(t, "santosh", "DELETE", path+"/tasks/"+gone.ID, gone.Rev, nil, 200, nil)
	if err := arrive(t, o, solo, "santosh", gone.ID, gone.Rev, map[string]any{"task": doc}, 403); err != factory.ErrMovedStillHere {
		t.Fatalf("the copy of a task deleted for Undo: %q", err)
	}

	made := abirsAfiTask(t, o, path)
	if err := moveAt(t, o, path, solo, "santosh", made.ID, made.Rev, made.Rev+1, keepAsIs, 403); err != factory.ErrMovedOutOfReview {
		t.Fatalf("abir's Afi work released into santosh's own project: %q", err)
	}
	var rel struct {
		Payload map[string]any `json:"payload"`
	}
	o.do(t, "santosh", "POST", path+"/tasks/"+made.ID+"/place-transfer", -1, map[string]any{"action": "release", "rev": made.Rev, "token": "rel_" + made.ID, "person": "santosh"}, 200, &rel)
	rel.Payload["task"].(map[string]any)["rev"] = made.Rev + 1
	arrive(t, o, path, "santosh", made.ID, made.Rev+1, rel.Payload, 200)
	if got := taskIn(t, o, path, made.ID); got.Owner.ID != "abir" || got.DoneBy.Kind != factory.TaskByAfi {
		t.Fatalf("back where abir reviews it: owner %s, doer %s", got.Owner.ID, got.DoneBy.Kind)
	}
}

// AN OWNER WHO CANNOT EDIT HERE CANNOT REVIEW (review round 6 of PR 3170):
// abir was lowered to view while Afi worked his task, and Afi's done then
// raised a review nobody could answer. Now it ends as the lowering ends an
// open one: santosh takes it over, in Up next.
func TestAReviewRaisedForAnOwnerWhoCannotEditEndsAsTakeItOver(t *testing.T) {
	o, path := taskOrg(t, "edit")
	made := abirsAfiTask(t, o, path)
	view := []factory.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &view}, 200, nil)
	run := &agentDoor{h: o.h, id: path[len("/v1/workstreams/"):], asker: "santosh", runTask: made.ID}
	out, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+made.ID+`","state":"done","handoff":"Notion wins."}`))
	if err != nil {
		t.Fatal(err)
	}
	got := taskIn(t, o, path, made.ID)
	if factory.InReview(got) || got.State != factory.TaskUpNext || got.Owner.ID != "santosh" ||
		got.DoneBy.Kind != factory.TaskByPerson || got.DoneBy.ID != "santosh" {
		t.Fatalf("after Afi's done: owner %s, %s, doer %s/%s, ask %v", got.Owner.ID, got.State, got.DoneBy.Kind, got.DoneBy.ID, got.Ask)
	}
	if !strings.Contains(out, "can no longer review") {
		t.Fatalf("Afi was told: %q", out)
	}
}

// A STEWARD'S MOVE KEEPS THE THREAD AND WHO DID WHAT (review round 6 of PR
// 3170): santosh moved abir's task back with its thread rewritten and with
// abir named as who stopped it, sent it back and overturned what Afi
// assumed. Now each is this server's record; a line the document adds
// arrives only as santosh's own comment (review round 7), never as abir's.
func TestAStewardsMoveKeepsTheThreadAndWhoDidWhat(t *testing.T) {
	o, path := taskOrg(t, "edit")
	own := o.task(t, "abir", path, api.TaskCreate{Title: "Compare the tools", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "abir", "POST", path+"/tasks/"+own.ID+"/comment", -1, map[string]string{"text": "Use the March numbers."}, 201, nil)
	run := &agentDoor{h: o.h, id: path[len("/v1/workstreams/"):], asker: "abir", runTask: own.ID}
	if _, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+own.ID+`","assumed":["Used Notion's export."]}`)); err != nil {
		t.Fatal(err)
	}
	cur := taskIn(t, o, path, own.ID)
	if len(cur.Assumed) != 1 {
		t.Fatalf("assumed: %+v", cur.Assumed)
	}
	abir := map[string]any{"id": "abir", "name": "abir"}
	moveAt(t, o, path, path, "santosh", own.ID, cur.Rev, cur.Rev+1, func(m map[string]any, p map[string]any) {
		m["stopped_by"] = abir
		m["sent_back"] = map[string]any{"by": abir, "why": "Start over."}
		m["assumed"].([]any)[0].(map[string]any)["overturned_by"] = abir
		p["events"] = []any{map[string]any{"id": "te_fake", "task": own.ID, "at": "2026-12-22T00:00:00Z",
			"by": map[string]any{"kind": "person", "id": "abir", "name": "abir"}, "kind": factory.TaskEventComment, "text": "Ship it as is."}}
	}, 200)
	got := taskIn(t, o, path, own.ID)
	if got.StoppedBy != nil || got.SentBack != nil || len(got.Assumed) != 1 || got.Assumed[0].OverturnedBy != nil {
		t.Fatalf("the document's word was kept: stopped by %v, sent back %v, assumed %+v", got.StoppedBy, got.SentBack, got.Assumed)
	}
	var thread api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", path+"/tasks/"+own.ID+"/events", -1, nil, 200, &thread)
	said := []string{}
	for _, e := range thread.Events {
		said = append(said, e.By.ID+" "+e.Kind+": "+e.Text)
	}
	if got := strings.Join(said, "\n"); !strings.Contains(got, "abir comment: Use the March numbers.") ||
		!strings.Contains(got, "santosh comment: Ship it as is.") || strings.Contains(got, "abir comment: Ship it as is.") {
		t.Fatalf("the thread was rewritten: %q", said)
	}
}

// A MOVED TASK BRINGS NONE OF THE SERVER'S QUESTIONS (review round 6 of PR
// 3170): release refuses a task with one open, and arrival took one the
// document wrote, whose answer the server would act on. Now it is refused,
// from anyone.
func TestAMovedTaskBringsNoneOfTheServersQuestions(t *testing.T) {
	o, path := taskOrg(t, "edit")
	for _, id := range []string{factory.CantDoAskID + "1", factory.LimitAskID + "budget_1", factory.FileChangedAskID + "1", factory.ConflictAskID + "1"} {
		made := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft " + id, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
		err := moveAt(t, o, path, path, "santosh", made.ID, made.Rev, made.Rev+1, func(m map[string]any, _ map[string]any) {
			m["state"] = factory.TaskNeeds
			m["ask"] = map[string]any{"id": id, "title": "Go on?", "options": []any{map[string]any{"id": "o1", "label": "Yes"}}}
		}, 403)
		if err != factory.ErrMovedServerAsk {
			t.Fatalf("%s arrived: %q", id, err)
		}
	}
}

// raceAnswer changes task id of ws, once, between an answer's read and its
// write.
func raceAnswer(t *testing.T, o *wsOrg, ws, id string) *bool {
	t.Helper()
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
				if err := o.st.EditWorkstreamTasks(func(tw store.TaskWrite) error {
					all, err := tw.Tasks(ws)
					if err != nil {
						return err
					}
					for _, k := range all {
						if k.ID == id {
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
	return &raced
}

// AN ANSWER REFUSED KEEPS NONE OF ITS EFFECTS (review round 6 of PR 3170):
// Keep going at the project's monthly limit let paid work go past it before
// the answer's write, which then refused the answer for a change made since.
// Now the approval is kept in that write: a refused answer keeps none, and
// the answer given again keeps it, and the run goes on.
func TestARefusedKeepGoingDoesNotLetPaidWorkPastTheLimit(t *testing.T) {
	o, path := taskOrg(t, "edit")
	afiAcceptsItsOwnWork(t, o, "santosh", path)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Task == nil {
			return AgentTurnEnd{}, nil
		}
		if err := turn.CheckSpend(0.01); err != nil {
			<-ctx.Done()
			return AgentTurnEnd{}, ctx.Err()
		}
		_, err := turn.Door.(workDoor).Work(ctx, "ws_task_update", json.RawMessage(`{"task":"`+turn.Task.ID+`","state":"done","handoff":"Did it."}`))
		return AgentTurnEnd{}, err
	})
	o.do(t, "santosh", "POST", path+"/spend", -1, map[string]any{"usd": 0.12}, 200, nil)
	var limit api.ScopeLimit
	o.do(t, "santosh", "GET", path+"/limits", -1, nil, 200, &limit)
	o.do(t, "santosh", "PUT", path+"/limits", limit.Rev, map[string]any{"month": limit.Month, "limit_usd": 0.10, "at_cap_behavior": factory.AtCapAsk}, 200, &limit)
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Asked", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+made.ID, made.Rev, map[string]any{"state": "running"}, 200, nil)
	var paused api.WorkstreamTask
	waitFor(t, func() bool {
		paused = o.one(t, path, made.ID)
		return paused.State == factory.TaskNeeds && paused.Ask != nil
	})
	if !isProjectCapAsk(*paused.Ask) {
		t.Fatalf("paused on %+v", paused.Ask)
	}

	raced := raceAnswer(t, o, path[len("/v1/workstreams/"):], made.ID)
	keepGoing := map[string]any{"ask": paused.Ask.ID, "option": limitKeepGoing}
	o.do(t, "santosh", "POST", path+"/tasks/"+made.ID+"/answer", -1, keepGoing, 409, nil)
	if !*raced {
		t.Fatal("the change never raced the answer")
	}
	o.do(t, "santosh", "GET", path+"/limits", -1, nil, 200, &limit)
	if limit.PastLimitApproved {
		t.Fatal("the refused Keep going let paid work go past the limit")
	}

	o.do(t, "santosh", "POST", path+"/tasks/"+made.ID+"/answer", -1, keepGoing, 200, nil)
	waitFor(t, func() bool { return o.one(t, path, made.ID).State == factory.TaskDone })
	o.do(t, "santosh", "GET", path+"/limits", -1, nil, 200, &limit)
	if !limit.PastLimitApproved {
		t.Fatalf("Keep going was not kept: %+v", limit)
	}
}
