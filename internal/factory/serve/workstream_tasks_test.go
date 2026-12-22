package serve

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// taskOrg is santosh's workstream shared with abir at role.
func taskOrg(t *testing.T, role string) (*wsOrg, string) {
	t.Helper()
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: role}}
	o.do(t, "santosh", "PUT", "/v1/workstreams/"+ws.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	return o, "/v1/workstreams/" + ws.ID
}

func (o *wsOrg) task(t *testing.T, who, path string, body api.TaskCreate) api.WorkstreamTask {
	t.Helper()
	var out api.WorkstreamTask
	o.do(t, who, "POST", path+"/tasks", -1, body, 201, &out)
	return out
}

func (o *wsOrg) tasks(t *testing.T, who, path string) []api.WorkstreamTask {
	t.Helper()
	var out api.WorkstreamTasks
	o.do(t, who, "GET", path+"/tasks", -1, nil, 200, &out)
	return out.Tasks
}

func TestViewReadsTasksAndEditWritesThem(t *testing.T) {
	o, path := taskOrg(t, "view")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft the March release notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	if made.Owner.ID != "santosh" || made.State != factory.TaskUpNext || made.CreatedBy.ID != "santosh" {
		t.Fatalf("made %+v", made)
	}
	if got := o.tasks(t, "abir", path); len(got) != 1 || got[0].ID != made.ID {
		t.Fatalf("abir reads %+v", got)
	}
	o.do(t, "abir", "POST", path+"/tasks", -1, api.TaskCreate{Title: "Mine", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}}, 403, nil)
	o.do(t, "abir", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]string{"text": "hello"}, 403, nil)
	o.do(t, "mia", "GET", path+"/tasks", -1, nil, 404, nil)
}

func TestOnlyTheOwnerAnswersAnAskOverTheWireAndEveryoneMeansTheFirstAnswer(t *testing.T) {
	o, path := taskOrg(t, "edit")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft the March release notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	ask := map[string]any{"ask": factory.TaskAsk{Title: "Publish the notes to the website?", Options: []factory.TaskAskOption{{ID: "publish", Label: "Publish notes", Recommended: true}}}}
	var asked api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+made.ID, made.Rev, ask, 200, &asked)
	if asked.State != factory.TaskNeeds || asked.Ask == nil {
		t.Fatalf("asked %+v", asked)
	}
	o.do(t, "abir", "POST", path+"/tasks/"+made.ID+"/answer", -1, api.TaskAnswer{Option: "publish"}, 403, nil)
	var answered api.WorkstreamTask
	o.do(t, "santosh", "POST", path+"/tasks/"+made.ID+"/answer", -1, api.TaskAnswer{Option: "publish"}, 200, &answered)
	if answered.Ask != nil || answered.AnsweredBy == nil || answered.AnsweredBy.ID != "santosh" {
		t.Fatalf("answered %+v", answered)
	}

	// Owner Everyone: abir, who edits, answers first; santosh's answer finds it decided.
	every := o.task(t, "santosh", path, api.TaskCreate{Title: "Pick a tagline", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}, Owner: &factory.TaskOwner{Kind: factory.TaskOwnerEveryone}})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+every.ID, every.Rev, ask, 200, &asked)
	o.do(t, "abir", "POST", path+"/tasks/"+every.ID+"/answer", -1, api.TaskAnswer{Option: "publish"}, 200, &answered)
	if answered.AnsweredBy.ID != "abir" {
		t.Fatalf("answered by %+v", answered.AnsweredBy)
	}
	o.do(t, "santosh", "POST", path+"/tasks/"+every.ID+"/answer", -1, api.TaskAnswer{Option: "publish"}, 409, nil)
	var events api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", path+"/tasks/"+every.ID+"/events", -1, nil, 200, &events)
	var answer api.WorkstreamTaskEvent
	for _, e := range events.Events {
		if e.Kind == factory.TaskEventAnswered {
			answer = e
		}
	}
	if answer.Kind != factory.TaskEventAnswered || answer.By.ID != "abir" {
		t.Fatalf("the thread does not record who answered: %+v", events.Events)
	}
}

func TestOnlyTheOwnerTicksAPersonTaskAndTheTickReleasesWhatWaits(t *testing.T) {
	o, path := taskOrg(t, "edit")
	interviews := o.task(t, "santosh", path, api.TaskCreate{Title: "Run five user interviews", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir", Name: "abir"},
		Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir", Name: "abir"}})
	summary := o.task(t, "santosh", path, api.TaskCreate{Title: "Summarize the interviews", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}, WaitingOn: []string{interviews.ID}})
	// The workstream's steward may mark it done for abir only with a reason
	// (walkthrough #64); a bare tick from them is refused and asks for one.
	o.do(t, "santosh", "PATCH", path+"/tasks/"+interviews.ID, interviews.Rev, map[string]any{"state": "done"}, 422, nil)
	var ticked api.WorkstreamTask
	o.do(t, "abir", "PATCH", path+"/tasks/"+interviews.ID, interviews.Rev, map[string]any{"state": "done"}, 200, &ticked)
	if ticked.State != factory.TaskDone {
		t.Fatalf("ticked %+v", ticked)
	}
	var released api.WorkstreamTask
	o.do(t, "santosh", "GET", path+"/tasks/"+summary.ID, -1, nil, 200, &released)
	// Released, not running: nothing has woken Afi (live use, L1 F5, L2 #4).
	if released.State != factory.TaskUpNext || released.Rev != summary.Rev {
		t.Fatalf("the waiting task is %q rev %d, want up next and untouched", released.State, released.Rev)
	}
	var thread api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", path+"/tasks/"+summary.ID+"/events", -1, nil, 200, &thread)
	if n := len(thread.Events); n == 0 || thread.Events[n-1].Text != "Ready to start: Run five user interviews is done" {
		t.Fatalf("the released task's thread: %+v", thread.Events)
	}
	// A stale rev is refused, as every workstream part is.
	o.do(t, "abir", "PATCH", path+"/tasks/"+interviews.ID, interviews.Rev, map[string]any{"state": "up_next"}, 412, nil)
}

func TestWaitingOnRefusesACircleOverTheWire(t *testing.T) {
	o, path := taskOrg(t, "edit")
	a := o.task(t, "santosh", path, api.TaskCreate{Title: "A", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	b := o.task(t, "santosh", path, api.TaskCreate{Title: "B", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}, WaitingOn: []string{a.ID}})
	o.do(t, "santosh", "PATCH", path+"/tasks/"+a.ID, a.Rev, map[string]any{"waiting_on": []string{b.ID}}, 422, nil)
}

func TestACommentNeverReopensADoneTaskAndSendBackDoes(t *testing.T) {
	// Live use, L4 F3 and L2 #8: a comment reopened finished work, and a
	// reviewer had no way to send it back on purpose.
	o, path := taskOrg(t, "edit")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Write the memo", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir", Name: "abir"},
		Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir", Name: "abir"}})
	var cur api.WorkstreamTask
	o.do(t, "abir", "PATCH", path+"/tasks/"+made.ID, made.Rev, map[string]any{"state": "done"}, 200, &cur)
	o.do(t, "santosh", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]string{"text": "Receipt attached."}, 201, nil)
	var after api.WorkstreamTask
	o.do(t, "abir", "GET", path+"/tasks/"+made.ID, -1, nil, 200, &after)
	if after.State != factory.TaskDone || after.Rev != cur.Rev {
		t.Fatalf("a comment on a done task left it %q rev %d", after.State, after.Rev)
	}
	// santosh, the reviewer, sends it back with a reason; abir sees who and why.
	o.do(t, "santosh", "PATCH", path+"/tasks/"+made.ID, after.Rev, map[string]any{"state": "up_next", "state_reason": "section 2 uses last year's numbers"}, 200, &cur)
	if cur.State != factory.TaskUpNext || !strings.HasPrefix(cur.StateReason, "Sent back by ") || !strings.HasSuffix(cur.StateReason, ": section 2 uses last year's numbers") {
		t.Fatalf("sent back %+v", cur)
	}
	o.do(t, "abir", "PATCH", path+"/tasks/"+made.ID, cur.Rev, map[string]any{"owner": factory.TaskOwner{Kind: "person", ID: "santosh", Name: "santosh"}}, 200, &cur)
	if cur.Owner.ID != "santosh" {
		t.Fatalf("owner %+v", cur.Owner)
	}
}

func TestAfisOfferIsTakenWithFiveSecondsToUndo(t *testing.T) {
	o, path := taskOrg(t, "edit")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	var comment, offer, taken, undone api.WorkstreamTaskEvent
	o.do(t, "abir", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]string{"text": "Mention the import fix."}, 201, &comment)
	o.do(t, "santosh", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]string{"kind": "offer", "text": "Afi can add this to the draft", "offer_for": comment.ID}, 201, &offer)
	if offer.By.Kind != factory.TaskByAfi || offer.Offer.State != factory.OfferOpen {
		t.Fatalf("offer %+v", offer)
	}
	o.do(t, "abir", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]any{"offer": api.TaskOfferSet{Event: offer.ID, State: "taken"}}, 200, &taken)
	if taken.Offer.TakenBy.ID != "abir" || taken.UndoUntil == "" {
		t.Fatalf("taken %+v", taken)
	}
	o.do(t, "santosh", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]any{"offer": api.TaskOfferSet{Event: offer.ID, State: "open"}}, 200, &undone)
	if undone.Offer.State != factory.OfferOpen {
		t.Fatalf("undone %+v", undone)
	}
}

func TestMovingATaskTakesItsThreadToTheOtherWorkstream(t *testing.T) {
	o, path := taskOrg(t, "edit")
	other := o.create(t, "santosh", api.WorkstreamNew{Name: "Meal planner"})
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "santosh", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]string{"text": "first"}, 201, nil)
	var moved api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+made.ID, made.Rev, map[string]any{"move_to": other.ID}, 200, &moved)
	if moved.WS != other.ID {
		t.Fatalf("moved %+v", moved)
	}
	if got := o.tasks(t, "santosh", path); len(got) != 0 {
		t.Fatalf("still here: %+v", got)
	}
	var events api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", "/v1/workstreams/"+other.ID+"/tasks/"+made.ID+"/events", -1, nil, 200, &events)
	if len(events.Events) != 2 || events.Events[0].Text != "first" || events.Events[1].Kind != factory.TaskEventMoved {
		t.Fatalf("thread %+v", events.Events)
	}
}

// START ALL RUNS A CHAT'S TASKS ON THE SERVER TOO (lane L1, E2 F7), so a
// server that cannot run agents refuses with the reason and keeps nothing:
// every task stays in Up next, never Running with nothing behind it. A
// server that can run them is TestAStartOnTheServerWakesAfiAndOnlyThenSaysRunning's
// Start all.
func TestStartAllOnAChatsTasksWithNoRunnerStartsNothingAndSaysWhy(t *testing.T) {
	o, path := taskOrg(t, "edit")
	g := &factory.TaskGroup{Name: "Release 2.4", Kind: "batch"}
	var first api.WorkstreamTask
	for i := range 5 {
		task := o.task(t, "santosh", path, api.TaskCreate{Title: "Part " + strconv.Itoa(i), DoneBy: factory.TaskDoneBy{Kind: factory.TaskByChat, ChatID: "c1", Name: "Release 2.4"}, Group: g})
		if i == 0 {
			first = task
		}
	}
	o.do(t, "abir", "POST", path+"/tasks/start_all", -1, api.TasksStartAll{Group: first.Group.ID}, 409, nil)
	for _, task := range o.tasks(t, "santosh", path) {
		if task.State != factory.TaskUpNext {
			t.Fatalf("%s is %q after a refused start all", task.Title, task.State)
		}
	}
	o.do(t, "abir", "PATCH", path+"/tasks/"+first.ID, first.Rev, map[string]any{"state": "running"}, 409, nil)
}

func TestAJobInTheWorkstreamIsAFactoryTaskNeverACopy(t *testing.T) {
	o, path := taskOrg(t, "edit")
	it, err := o.st.Create(factory.Item{Repo: "acme/api", Title: "Fix import for recipes without a photo", State: factory.StateRunning, Assignee: "santosh"})
	if err != nil {
		t.Fatal(err)
	}
	o.do(t, "santosh", "PUT", path+"/jobs/"+strconv.Itoa(it.ID), -1, nil, 200, nil)
	got := o.tasks(t, "abir", path)
	if len(got) != 1 || got[0].ID != "job:"+strconv.Itoa(it.ID) || got[0].DoneBy.Kind != factory.TaskByFactory || got[0].State != factory.TaskRunning || got[0].Owner.ID != "santosh" {
		t.Fatalf("tasks %+v", got)
	}
	// Handing it on keeps an overlay; the job itself is not copied or changed.
	var handed api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+got[0].ID, got[0].Rev, map[string]any{"owner": factory.TaskOwner{Kind: "person", ID: "abir", Name: "abir"}}, 200, &handed)
	if handed.Owner.ID != "abir" || handed.State != factory.TaskRunning {
		t.Fatalf("handed %+v", handed)
	}
	o.do(t, "abir", "PATCH", path+"/tasks/"+got[0].ID, handed.Rev, map[string]any{"state": "done"}, 409, nil)
	o.do(t, "santosh", "POST", path+"/tasks", -1, api.TaskCreate{Title: "x", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByFactory, Job: it.ID}}, 422, nil)
}

func TestReopeningATaskMakesWhatWaitsOnItWaitAgain(t *testing.T) {
	// Final spec, Tasks › Rules: "Reopening a task makes every task that waits
	// on it wait again." One already running goes back to Up next; each says why.
	o, path := taskOrg(t, "edit")
	o.afiAtWork(t) // Post the notes is running because Afi took it (#2695).
	notes := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft the release notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	post := o.task(t, "santosh", path, api.TaskCreate{Title: "Post the notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}, WaitingOn: []string{notes.ID}})
	var done, running, back, after api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+notes.ID, notes.Rev, map[string]any{"state": "done"}, 200, &done)
	o.do(t, "santosh", "GET", path+"/tasks/"+post.ID, -1, nil, 200, &running)
	o.do(t, "santosh", "PATCH", path+"/tasks/"+post.ID, running.Rev, map[string]any{"state": "running"}, 200, &running)
	o.do(t, "abir", "PATCH", path+"/tasks/"+notes.ID, done.Rev, map[string]any{"state": "up_next", "state_reason": "mention the import fix"}, 200, &back)
	o.do(t, "santosh", "GET", path+"/tasks/"+post.ID, -1, nil, 200, &after)
	if after.State != factory.TaskUpNext || after.Rev != running.Rev+1 {
		t.Fatalf("what waits on the reopened task is %q rev %d, want up next rev %d", after.State, after.Rev, running.Rev+1)
	}
	var thread api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", path+"/tasks/"+post.ID+"/events", -1, nil, 200, &thread)
	if n := len(thread.Events); n == 0 || thread.Events[n-1].Text != "Waiting again: Draft the release notes was reopened" {
		t.Fatalf("the waiting task's thread: %+v", thread.Events)
	}
}

func TestAStopSaysWhoStoppedIt(t *testing.T) {
	// abir asked for it, so abir owns it and may stop it (only the owner or whoever looks after the workstream stops a task).
	o, path := taskOrg(t, "edit")
	o.afiAtWork(t) // Starting it again wakes Afi (#2695).
	made := o.task(t, "abir", path, api.TaskCreate{Title: "Draft the release notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	var stopped, again api.WorkstreamTask
	o.do(t, "abir", "PATCH", path+"/tasks/"+made.ID, made.Rev, map[string]any{"state": "stopped"}, 200, &stopped)
	if stopped.StoppedBy == nil || stopped.StoppedBy.ID != "abir" {
		t.Fatalf("stopped_by %+v, want abir", stopped.StoppedBy)
	}
	var thread api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", path+"/tasks/"+made.ID+"/events", -1, nil, 200, &thread)
	// The line names the person by the name they joined with, never the handle (E1 F10).
	if n := len(thread.Events); n == 0 || thread.Events[n-1].By.ID != "abir" || thread.Events[n-1].By.Name == "abir" || thread.Events[n-1].Text != "Stopped by "+thread.Events[n-1].By.Name {
		t.Fatalf("the thread: %+v", thread.Events)
	}
	o.do(t, "santosh", "PATCH", path+"/tasks/"+made.ID, stopped.Rev, map[string]any{"state": "running"}, 200, &again)
	if again.StoppedBy != nil {
		t.Fatalf("started again, stopped_by is %+v", again.StoppedBy)
	}
}

func TestTaskTransferChecksOwnerRecipientAndRevision(t *testing.T) {
	o, path := taskOrg(t, "edit")
	task := o.task(t, "abir", path, api.TaskCreate{Title: "Keep an owner", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	toAbir := map[string]string{"owner_id": "abir"}
	o.do(t, "abir", "POST", url+"/transfer", task.Rev, map[string]string{"owner_id": ""}, 422, nil)
	o.do(t, "abir", "POST", url+"/transfer", task.Rev, map[string]string{"owner_id": "mia"}, 422, nil)
	var moved api.WorkstreamTask
	o.do(t, "abir", "POST", url+"/transfer", task.Rev, map[string]string{"owner_id": "santosh"}, 200, &moved)
	if moved.Owner.ID != "santosh" || moved.Rev != task.Rev+1 || moved.DoneBy != task.DoneBy {
		t.Fatalf("transfer returned %+v", moved)
	}
	o.do(t, "santosh", "POST", url+"/transfer", task.Rev, toAbir, 412, nil)
	o.do(t, "abir", "POST", url+"/transfer", moved.Rev, toAbir, 403, nil)
	o.do(t, "abir", "PATCH", url, moved.Rev, map[string]any{"owner": factory.TaskOwner{Kind: "person", ID: "abir"}}, 403, nil)
	o.do(t, "santosh", "GET", url, -1, nil, 200, &moved)
	if moved.Owner.ID != "santosh" {
		t.Fatalf("rejected transfer left owner %+v", moved.Owner)
	}
}

// HANDING A TASK OVER KEEPS ITS HANDER IN VIEW, AND ITS OWNER HEARS OF A NEW
// DOER (usability walkthrough 2026-12-19, #36 and #54). santosh hands his task
// to abir and keeps following it; when santosh, who looks after the project,
// then gives abir's task to himself to do, abir is told who did it. abir's own
// change tells nobody. The project lets Afi's done stand: where it reviews
// Afi's work, only abir takes his task off Afi (factory.ErrReviewedDoer).
func TestHandingOverKeepsTheHanderFollowingAndTellsTheOwnerOfANewDoer(t *testing.T) {
	o, path := taskOrg(t, "edit")
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	rules := ws.Rules
	rules.AcceptsAgentWork = factory.AcceptsAgentWorkAgent
	o.do(t, "santosh", "PATCH", path, ws.Rev, map[string]any{"rules": rules}, 200, nil)
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Write the recommendation", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	url := path + "/tasks/" + task.ID
	o.do(t, "santosh", "POST", url+"/transfer", task.Rev, map[string]string{"owner_id": "abir"}, 200, &task)
	following := func(who string) bool {
		t.Helper()
		for _, x := range o.tasks(t, who, path) {
			if x.ID == task.ID {
				return x.Following
			}
		}
		t.Fatalf("%s cannot read the task", who)
		return false
	}
	if !following("santosh") {
		t.Fatal("santosh handed the task over and stopped following it")
	}
	if following("abir") {
		t.Fatal("abir follows the task handed to him: it is his, so its news reaches him anyway")
	}

	const title = "Who does it changed on Write the recommendation"
	o.do(t, "santosh", "PATCH", url, task.Rev, map[string]any{"done_by": factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "santosh"}}, 200, &task)
	told, unread := noticesTitled(o.activityOf(t, "abir"), title)
	if len(told) != 1 || unread != 1 || !strings.Contains(told[0].Preview, "handed this from Afi to") {
		t.Fatalf("abir was told %+v", told)
	}
	o.do(t, "abir", "PATCH", url, task.Rev, map[string]any{"done_by": factory.TaskDoneBy{Kind: factory.TaskByAfi}}, 200, &task)
	if told, _ = noticesTitled(o.activityOf(t, "abir"), title); len(told) != 1 {
		t.Fatalf("abir was told of his own change: %+v", told)
	}
	if told, _ = noticesTitled(o.activityOf(t, "santosh"), title); len(told) != 0 {
		t.Fatalf("santosh, who does not own it, was told: %+v", told)
	}
}

// A PERSON WHO COMMENTS FOLLOWS THE TASK (usability walkthrough 2026-12-19,
// #63): abir comments on santosh's task and from then on follows it, so the
// reply to his comment reaches him.
func TestCommentingFollowsTheTask(t *testing.T) {
	o, path := taskOrg(t, "edit")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Write the recommendation", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	following := func(who string) bool {
		t.Helper()
		for _, x := range o.tasks(t, who, path) {
			if x.ID == task.ID {
				return x.Following
			}
		}
		t.Fatalf("%s cannot read the task", who)
		return false
	}
	if following("abir") {
		t.Fatal("abir follows a task he has not touched")
	}
	o.do(t, "abir", "POST", path+"/tasks/"+task.ID+"/comment", -1, map[string]string{"text": "Which plan do we compare against?"}, 201, nil)
	if !following("abir") {
		t.Fatal("abir commented and does not follow the task, so the reply would not reach him")
	}
	o.do(t, "santosh", "POST", path+"/tasks/"+task.ID+"/comment", -1, map[string]string{"text": "The team plan."}, 201, nil)
	if following("santosh") {
		t.Fatal("santosh follows his own task: its news reaches him anyway")
	}
}

// Walkthrough #74: Bob's review comment never reached the Decide task. A
// person who marks their task done without a hand-off hands on what they
// said on it; a hand-off they write is kept as written.
func TestMarkingAPersonsTaskDoneHandsOnTheirComments(t *testing.T) {
	o, path := taskOrg(t, "edit")
	abir := factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir", Name: "abir"}
	rev := func(id string) int {
		t.Helper()
		for _, x := range o.tasks(t, "santosh", path) {
			if x.ID == id {
				return x.Rev
			}
		}
		t.Fatalf("no task %s", id)
		return 0
	}
	review := o.task(t, "santosh", path, api.TaskCreate{Title: "Review the recommendation", DoneBy: abir})
	url := path + "/tasks/" + review.ID
	o.do(t, "abir", "POST", url+"/comment", -1, map[string]string{"text": "Fine, but the team plan costs more."}, 201, nil)
	o.do(t, "abir", "PATCH", url, rev(review.ID), map[string]any{"state": factory.TaskDone}, 200, &review)
	if !strings.Contains(review.Handoff, "commented: “Fine, but the team plan costs more.”") {
		t.Fatalf("the review's hand-off is %q", review.Handoff)
	}

	// Reopened and finished again, it hands on what was said since (review
	// of PR 3170): the first verdict no longer stands for the second.
	o.do(t, "abir", "PATCH", url, rev(review.ID), map[string]any{"state": factory.TaskUpNext}, 200, &review)
	o.do(t, "abir", "POST", url+"/comment", -1, map[string]string{"text": "Second look: the team plan is fine after all."}, 201, nil)
	o.do(t, "abir", "PATCH", url, rev(review.ID), map[string]any{"state": factory.TaskDone}, 200, &review)
	if !strings.Contains(review.Handoff, "“Second look: the team plan is fine after all.”") {
		t.Fatalf("the review finished again hands on %q", review.Handoff)
	}

	written := o.task(t, "santosh", path, api.TaskCreate{Title: "Check the numbers", DoneBy: abir})
	wurl := path + "/tasks/" + written.ID
	o.do(t, "abir", "POST", wurl+"/comment", -1, map[string]string{"text": "Two typos."}, 201, nil)
	o.do(t, "abir", "PATCH", wurl, rev(written.ID), map[string]any{"state": factory.TaskDone, "handoff": "All checked."}, 200, &written)
	if written.Handoff != "All checked." {
		t.Fatalf("a written hand-off became %q", written.Handoff)
	}
	// A written hand-off is kept when the task is finished again.
	o.do(t, "abir", "PATCH", wurl, rev(written.ID), map[string]any{"state": factory.TaskUpNext}, 200, &written)
	o.do(t, "abir", "PATCH", wurl, rev(written.ID), map[string]any{"state": factory.TaskDone}, 200, &written)
	if written.Handoff != "All checked." {
		t.Fatalf("a written hand-off finished again became %q", written.Handoff)
	}
}

// A comment that starts a named agent's paid turn needs Edit, as the estimate
// it is approved from does: Comment alone adds words and spends nothing.
func TestCanCommentCannotStartAnAgentTurnFromAComment(t *testing.T) {
	o, path := taskOrg(t, "comment")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	var refused map[string]any
	o.do(t, "abir", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]string{
		"text": "Tighten this.", "agent_chat": "ch_01J00000000000000000000000", "model": "openai/gpt-5", "approval": "quote",
	}, 403, &refused)
	if !strings.Contains(fmt.Sprint(refused), "for edit") {
		t.Fatalf("comment's agent turn refusal = %v", refused)
	}
	var thread struct {
		Events []api.WorkstreamTaskEvent `json:"events"`
	}
	o.do(t, "santosh", "GET", path+"/tasks/"+made.ID, -1, nil, 200, &thread)
	for _, e := range thread.Events {
		if e.Text == "Tighten this." {
			t.Fatalf("the refused comment was kept: %+v", e)
		}
	}
}

// EW7: a task's repository comes from the Factory job that does it, whether
// the task stands for the job or names it as its doer.
func TestTaskJobNamesTheJobThatDoesIt(t *testing.T) {
	if n := taskJob(factory.WorkstreamTask{ID: factory.JobTaskID(7)}); n != 7 {
		t.Fatalf("a job's own task names job %d", n)
	}
	if n := taskJob(factory.WorkstreamTask{ID: "tk_a", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByFactory, Job: 9}}); n != 9 {
		t.Fatalf("a task done by job 9 names job %d", n)
	}
	if n := taskJob(factory.WorkstreamTask{ID: "tk_b"}); n != 0 {
		t.Fatalf("a task no job does names job %d", n)
	}
}

// "CAN COMMENT" COMMENTS (owner, 2026-11-26: Cat had Can comment and every
// comment was refused with "only … for edit can change this workstream"). The
// comment verb is enough for a plain comment; any other note still needs Edit,
// and Can view is refused in words that say what is missing.
func TestCanCommentPostsAPlainCommentAndNothingMore(t *testing.T) {
	o, path := taskOrg(t, "comment")
	// The row says what the role allows, so the app hides the task's Owner and Done by (owner's video, 2026-11-26).
	var row api.Workstream
	o.do(t, "abir", "GET", path, -1, nil, 200, &row)
	if row.MyRole != "comment" || strings.Join(row.MyVerbs, ",") != "view,comment" {
		t.Fatalf("comment's row: role %q verbs %v", row.MyRole, row.MyVerbs)
	}
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Draft notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	var said api.WorkstreamTaskEvent
	o.do(t, "abir", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]string{"text": "Hi, this is Abir."}, 201, &said)
	if said.Text != "Hi, this is Abir." {
		t.Fatalf("comment = %+v", said)
	}
	o.do(t, "abir", "POST", path+"/tasks/"+made.ID+"/comment", -1, map[string]string{"kind": "offer", "text": "Afi can add this", "offer_for": said.ID}, 403, nil)
	var after api.WorkstreamTask
	o.do(t, "abir", "GET", path+"/tasks/"+made.ID, -1, nil, 200, &after)
	if after.Rev != made.Rev {
		t.Fatalf("a comment changed the task: rev %d → %d", made.Rev, after.Rev)
	}

	v, vpath := taskOrg(t, "view")
	vt := v.task(t, "santosh", vpath, api.TaskCreate{Title: "Draft notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	var refused map[string]any
	v.do(t, "abir", "POST", vpath+"/tasks/"+vt.ID+"/comment", -1, map[string]string{"text": "Hi"}, 403, &refused)
	if !strings.Contains(fmt.Sprint(refused), "not comment") {
		t.Fatalf("view's refusal = %v", refused)
	}
}

// Whoever looks after the workstream may give a task a new owner, as its owner
// may (owner decision, 20 Dec 2026): the project's owner handed a task to abir
// and could not take it back or pass it on. Someone who only edits may not.
func TestWhoeverLooksAfterTheWorkstreamReassignsATasksOwner(t *testing.T) {
	o, path := taskOrg(t, "edit")
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Write the recommendation", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi},
		Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir", Name: "abir"}})
	if made.Owner.ID != "abir" {
		t.Fatalf("made %+v", made.Owner)
	}
	var back api.WorkstreamTask
	o.do(t, "santosh", "PATCH", path+"/tasks/"+made.ID, made.Rev, map[string]any{"owner": factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "santosh"}}, 200, &back)
	if back.Owner.ID != "santosh" {
		t.Fatalf("the steward's reassignment left owner %+v", back.Owner)
	}
	mine := o.task(t, "santosh", path, api.TaskCreate{Title: "Decide", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "abir", "PATCH", path+"/tasks/"+mine.ID, mine.Rev, map[string]any{"owner": factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir"}}, 403, nil)
}
