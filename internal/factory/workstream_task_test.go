package factory

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var taskNow = time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)

func taskIDs() func() string {
	n := 0
	return func() string { n++; return "te_" + strconv.Itoa(n) }
}

func personTask(id, owner string) WorkstreamTask {
	return WorkstreamTask{
		ID: id, WS: "ws_pantry", Rev: 1, Title: "Run five user interviews", State: TaskUpNext,
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: owner, Name: owner}, DoneBy: TaskDoneBy{Kind: TaskByPerson, ID: owner, Name: owner},
		WaitingOn: []string{}, Results: []TaskResult{}, CreatedBy: PersonRef{ID: "priya", Name: "priya"},
	}
}

func afiTask(id, owner string, waits ...string) WorkstreamTask {
	t := personTask(id, owner)
	t.Title, t.DoneBy, t.WaitingOn = "Post the notes to Discord", TaskDoneBy{Kind: TaskByAfi}, waits
	if t.WaitingOn == nil {
		t.WaitingOn = []string{}
	}
	return t
}

func asking(t WorkstreamTask, at time.Time) WorkstreamTask {
	t.State = TaskNeeds
	t.Ask = &TaskAsk{ID: "a1", Title: "Publish the notes to the website?", AskedAt: at.Format(time.RFC3339Nano),
		Options: []TaskAskOption{{ID: "publish", Label: "Publish notes", Recommended: true}}}
	return t
}

var byPriya = TaskEventBy{Kind: TaskByPerson, ID: "priya", Name: "priya"}

func TestOnlyTheOwnerAnswersAnAsk(t *testing.T) {
	task := asking(afiTask("t1", "marco"), taskNow)
	if _, err := AnswerTask(task, "", "publish", "", TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, Standin{}, taskIDs(), taskNow); !errors.Is(err, ErrTaskNotAnswerer) {
		t.Fatalf("priya answered marco's Ask: %v", err)
	}
	ch, err := AnswerTask(task, "", "publish", "", TaskActor{Handle: "marco", Edit: true, Answer: true}, byPriya, Standin{}, taskIDs(), taskNow)
	if err != nil || ch.Task.Ask != nil || ch.Task.AnsweredBy.ID != "marco" || ch.Events[0].Kind != TaskEventAnswered || ch.Events[0].Option != "publish" {
		t.Fatalf("marco's answer: %+v %v", ch, err)
	}
}

func TestWithOwnerEveryoneTheFirstAnswerDecidesAndIsRecorded(t *testing.T) {
	task := asking(afiTask("t1", ""), taskNow)
	task.Owner = TaskOwner{Kind: TaskOwnerEveryone}
	if MayAnswer(task, TaskActor{Handle: "abir", Edit: false}, Standin{ID: ""}, taskNow) {
		t.Fatal("someone who only views answered")
	}
	ch, err := AnswerTask(task, "", "publish", "", TaskActor{Handle: "abir", Edit: true, Answer: true}, byPriya, Standin{}, taskIDs(), taskNow)
	if err != nil || ch.Task.AnsweredBy == nil || ch.Task.AnsweredBy.ID != "abir" {
		t.Fatalf("abir's answer: %+v %v", ch.Task.AnsweredBy, err)
	}
	if _, err := AnswerTask(ch.Task, "", "publish", "", TaskActor{Handle: "santosh", Edit: true, Answer: true}, byPriya, Standin{}, taskIDs(), taskNow); !errors.Is(err, ErrTaskNoAsk) {
		t.Fatalf("a second answer was taken: %v", err)
	}
}

func TestAnAskUnansweredForADayAlsoGoesToTheFallback(t *testing.T) {
	young := asking(afiTask("t1", "marco"), taskNow.Add(-TaskFallbackAfter+time.Minute))
	old := asking(afiTask("t2", "marco"), taskNow.Add(-TaskFallbackAfter))
	lena := TaskActor{Handle: "lena", Edit: true, Answer: true}
	if MayAnswer(young, lena, Standin{ID: "lena"}, taskNow) {
		t.Fatal("the fallback answered before a day")
	}
	if !MayAnswer(old, lena, Standin{ID: "lena"}, taskNow) {
		t.Fatal("the fallback cannot answer a day-old Ask")
	}
	if MayAnswer(old, lena, Standin{ID: ""}, taskNow) {
		t.Fatal("with no fallback, a day changes nothing")
	}
}

func TestOnlyTheOwnerTicksAPersonTaskAndTickingReleasesItsDependents(t *testing.T) {
	interviews := personTask("t1", "lena")
	post := afiTask("t2", "priya", "t1")
	signoff := personTask("t3", "priya")
	signoff.WaitingOn = []string{"t1"}
	all := []WorkstreamTask{interviews, post, signoff}
	done := TaskDone
	if _, err := ApplyPatch(interviews, TaskPatch{State: &done}, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, all, taskIDs(), taskNow); err == nil {
		t.Fatal("priya ticked lena's task")
	}
	ch, err := ApplyPatch(interviews, TaskPatch{State: &done}, TaskActor{Handle: "lena", Edit: true, Answer: true}, byPriya, all, taskIDs(), taskNow)
	if err != nil || ch.Task.State != TaskDone || ch.Task.DoneAt == "" {
		t.Fatalf("lena's tick: %+v %v", ch.Task, err)
	}
	// Released, not running: nothing has woken Afi (live use, L1 F5). It stays
	// up next, unchanged, and the person task is left to its owner.
	if len(ch.Released) != 1 || ch.Released[0].ID != "t2" || ch.Released[0].State != TaskUpNext || ch.Released[0].Rev != post.Rev {
		t.Fatalf("released %+v; want Afi's waiting task named, still up next", ch.Released)
	}
}

func TestWaitingOnIsTheSameWorkstreamNeverItselfNeverACircle(t *testing.T) {
	a, b := afiTask("a", "priya"), afiTask("b", "priya", "a")
	all := []WorkstreamTask{a, b}
	if err := CheckWaits("a", []string{"a"}, all); err == nil {
		t.Fatal("a task waited on itself")
	}
	if err := CheckWaits("a", []string{"b"}, all); err == nil {
		t.Fatal("a circle was allowed")
	}
	if err := CheckWaits("a", []string{"elsewhere"}, all); err == nil {
		t.Fatal("a wait on a task of another workstream was allowed")
	}
	if err := CheckWaits("c", []string{"a", "b"}, all); err != nil {
		t.Fatal(err)
	}
}

func TestACommentOnADoneTaskNeverReopensIt(t *testing.T) {
	// Live use, L4 F3: a receipt logged on a ticked task reopened it.
	task := afiTask("t1", "priya")
	task.State, task.DoneAt = TaskDone, "2026-11-15T10:00:00Z"
	for _, kind := range []string{TaskEventComment, TaskEventPosted} {
		ch, err := Note(task, TaskNote{Kind: kind, Text: "One more line about search, please"}, TaskActor{Handle: "marco", Edit: true, Answer: true}, byPriya, nil, taskIDs(), taskNow)
		if err != nil || ch.Task.State != TaskDone || ch.Task.DoneAt == "" || ch.Task.Rev != task.Rev || len(ch.Events) != 1 {
			t.Fatalf("%s on done: %+v %v", kind, ch, err)
		}
	}
}

func TestSendBackReopensADoneTaskAndSaysWhoAndWhy(t *testing.T) {
	// Live use, L2 #8: a reviewer could only send work back by commenting.
	memo := personTask("t1", "marco")
	memo.State, memo.DoneAt = TaskDone, "2026-11-15T10:00:00Z"
	all := []WorkstreamTask{memo}
	upNext, why := TaskUpNext, "the numbers in section 2 are last year's"
	ch, err := ApplyPatch(memo, TaskPatch{State: &upNext, StateReason: &why}, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, all, taskIDs(), taskNow)
	words := "Sent back by priya: " + why
	if err != nil || ch.Task.State != TaskUpNext || ch.Task.DoneAt != "" || ch.Task.StateReason != words || len(ch.Events) != 1 || ch.Events[0].Text != words {
		t.Fatalf("send back: %+v %v", ch, err)
	}
	done := TaskDone
	if _, err := ApplyPatch(ch.Task, TaskPatch{State: &done}, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, all, taskIDs(), taskNow); err == nil {
		t.Fatal("a reviewer ticked someone else's task done")
	}
	ticked, err := ApplyPatch(ch.Task, TaskPatch{State: &done}, TaskActor{Handle: "marco", Edit: true, Answer: true}, byPriya, all, taskIDs(), taskNow)
	if err != nil || ticked.Task.StateReason != "" {
		t.Fatalf("the owner's tick keeps the reason: %+v %v", ticked.Task, err)
	}
}

func TestHandingOnChangesTheOwnerAndSaysSo(t *testing.T) {
	task := afiTask("t1", "priya")
	to := TaskOwner{Kind: TaskOwnerPerson, ID: "marco", Name: "Marco"}
	ch, err := ApplyPatch(task, TaskPatch{Owner: &to}, TaskActor{Handle: "abir", Edit: true, Answer: true}, byPriya, []WorkstreamTask{task}, taskIDs(), taskNow)
	if err != nil || ch.Task.Owner != to || ch.Events[0].Kind != TaskEventHanded || ch.Events[0].Text != "Handed to Marco" {
		t.Fatalf("hand on: %+v %v", ch, err)
	}
}

func TestAfiOffersUnderACommentAnyoneTakesItAndTheOwnerUndoesWithinFiveSeconds(t *testing.T) {
	task := afiTask("t1", "priya")
	comment := WorkstreamTaskEvent{ID: "c1", Task: "t1", Kind: TaskEventComment, Text: "Mention the import fix."}
	if _, err := Note(task, TaskNote{Kind: TaskEventOffer, Text: "Afi can add this to the draft", OfferFor: "c1"}, TaskActor{Handle: "marco", Edit: true, Answer: true}, byPriya, []WorkstreamTaskEvent{comment}, taskIDs(), taskNow); err == nil {
		t.Fatal("a person made Afi's offer")
	}
	afi := TaskEventBy{Kind: TaskByAfi, Name: "Afi"}
	ch, err := Note(task, TaskNote{Kind: TaskEventOffer, Text: "Afi can add this to the draft", OfferFor: "c1"}, TaskActor{Handle: "marco", Edit: true, Answer: true}, afi, []WorkstreamTaskEvent{comment}, taskIDs(), taskNow)
	if err != nil || ch.Events[0].Offer.State != OfferOpen || ch.Task.State != task.State {
		t.Fatalf("offer: %+v %v (an offer never acts)", ch, err)
	}
	taken, err := SetOffer(task, ch.Events[0], OfferTaken, TaskActor{Handle: "marco", Edit: true, Answer: true}, TaskEventBy{Name: "marco"}, taskNow)
	if err != nil || taken.Offer.TakenBy.ID != "marco" || taken.UndoUntil != taskNow.Add(TaskOfferUndo).Format(time.RFC3339Nano) {
		t.Fatalf("take: %+v %v", taken, err)
	}
	if _, err := SetOffer(task, taken, OfferOpen, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, taskNow.Add(6*time.Second)); !errors.Is(err, ErrTaskUndoOver) {
		t.Fatalf("undo after five seconds: %v", err)
	}
	undone, err := SetOffer(task, taken, OfferOpen, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, taskNow.Add(4*time.Second))
	if err != nil || undone.Offer.State != OfferOpen || undone.UndoUntil != "" {
		t.Fatalf("owner's undo: %+v %v", undone, err)
	}
}

func TestStartAllNamesAGroupsReadyTasksAndStartsNone(t *testing.T) {
	g := &TaskGroup{ID: "grp_rel", Name: "Release 2.4", Kind: "batch"}
	a, b, c := afiTask("a", "priya"), afiTask("b", "priya", "a"), personTask("c", "lena")
	a.Group, b.Group, c.Group = g, g, g
	started := StartAll("grp_rel", []WorkstreamTask{a, b, c}, taskNow)
	if len(started) != 1 || started[0].ID != "a" || started[0].State != TaskUpNext || started[0].Rev != a.Rev {
		t.Fatalf("started %+v", started)
	}
}

func TestABatchNamedFiveTimesIsOneGroup(t *testing.T) {
	var all []WorkstreamTask
	for i := range 5 {
		task, err := NewTask("ws", "t"+strconv.Itoa(i), TaskCreate{Title: "Part " + strconv.Itoa(i), DoneBy: TaskDoneBy{Kind: TaskByChat, ChatID: "c1", Name: "Release 2.4"},
			Group: &TaskGroup{Name: "Release 2.4", Kind: "batch"}}, PersonRef{ID: "priya"}, TaskOwner{Kind: TaskOwnerEveryone}, all, taskNow)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, task)
	}
	for _, task := range all {
		if task.Group.ID != all[0].Group.ID {
			t.Fatalf("groups %q and %q", task.Group.ID, all[0].Group.ID)
		}
	}
}

func TestWhoeverAskedOwnsItAndWorkNobodyAskedForGoesToTheDefaultOwner(t *testing.T) {
	asked, _ := NewTask("ws", "t1", TaskCreate{Title: "Draft the notes", DoneBy: TaskDoneBy{Kind: TaskByAfi}}, PersonRef{ID: "priya", Name: "Priya"}, TaskOwner{Kind: TaskOwnerEveryone}, nil, taskNow)
	if asked.Owner.ID != "priya" {
		t.Fatalf("owner %+v", asked.Owner)
	}
	ordered, _ := NewTask("ws", "t2", TaskCreate{Title: "Draft the notes", DoneBy: TaskDoneBy{Kind: TaskByAfi}, CameFrom: &TaskCameFrom{Kind: TaskByOrder, OrderID: "o1", Name: "Every Monday"}},
		PersonRef{ID: "priya"}, TaskOwner{Kind: TaskOwnerPerson, ID: "marco", Name: "Marco"}, nil, taskNow)
	if ordered.Owner.ID != "marco" {
		t.Fatalf("owner %+v", ordered.Owner)
	}
}

func TestAFactoryJobIsATaskInTheAppsWords(t *testing.T) {
	for _, c := range []struct {
		it   Item
		want string
	}{
		{Item{State: StateRunning}, TaskRunning},
		{Item{State: StateQueued}, TaskUpNext},
		{Item{State: StateNew}, TaskUpNext},
		{Item{State: StateNeedsYou, QKind: QKindApprove}, TaskNeeds},
		{Item{State: StateNew, Failure: &Failure{Code: CodeMachineLost}}, TaskNoReport},
		{Item{State: StateNew, Failure: &Failure{Code: CodeCrash}}, TaskInterrupted},
		{Item{State: StateNew, Failure: &Failure{Code: CodeToolError, Detail: "tests failed"}}, TaskFailed},
		{Item{State: StateNew, Failure: &Failure{Code: CodeStopped}}, TaskStopped},
		{Item{State: StateDismissed}, TaskDone},
	} {
		if got, _ := JobTaskState(c.it); got != c.want {
			t.Errorf("%+v reads %q, want %q", c.it, got, c.want)
		}
	}
	for state, words := range map[string]string{TaskFailed: "Failed", TaskInterrupted: "Interrupted", TaskStopped: "Stopped by you", TaskNoReport: "Didn't report back"} {
		if StateWords(state) != words {
			t.Errorf("%s says %q", state, StateWords(state))
		}
	}
}

func TestAFactoryTasksAskIsTheJobsQuestion(t *testing.T) {
	it := Item{ID: 431, Title: "Fix import for recipes without a photo", State: StateNeedsYou, Assignee: "marco",
		Asking: &Asked{Question: "Merge pull request 431?", With: AskedYou, Options: []string{"Merge", "Not yet"}, Pick: "Merge", At: taskNow}}
	task := JobTask(it, "ws", nil, TaskOwner{Kind: TaskOwnerEveryone})
	if task.ID != "job:431" || task.DoneBy.Job != 431 || task.Owner.ID != "marco" || task.State != TaskNeeds {
		t.Fatalf("task %+v", task)
	}
	if task.Ask == nil || task.Ask.Title != "Merge pull request 431?" || !task.Ask.Options[0].Recommended {
		t.Fatalf("ask %+v", task.Ask)
	}
	to := TaskOwner{Kind: TaskOwnerPerson, ID: "priya", Name: "Priya"}
	handed := JobTask(it, "ws", &WorkstreamTask{Rev: 2, Owner: to}, TaskOwner{Kind: TaskOwnerEveryone})
	if handed.Owner != to || handed.Rev != 2 {
		t.Fatalf("the overlay's owner did not win: %+v", handed.Owner)
	}
	stop := TaskStopped
	if _, err := ApplyPatch(task, TaskPatch{State: &stop}, TaskActor{Handle: "marco", Edit: true, Answer: true}, byPriya, []WorkstreamTask{task}, taskIDs(), taskNow); !errors.Is(err, ErrTaskFactoryState) {
		t.Fatalf("a Factory task's state was set by hand: %v", err)
	}
}

// A STANDING ORDER'S TASK NAMES ITS RUN, so the holder's desk makes one task per
// run, and it is owned by the workstream's owner of incoming work.
func TestAStandingOrdersTaskKeepsItsRunAndTheDefaultOwner(t *testing.T) {
	in := TaskCreate{Title: "Draft the release notes", DoneBy: TaskDoneBy{Kind: TaskByAfi}, State: TaskRunning,
		CameFrom: &TaskCameFrom{Kind: TaskByOrder, OrderID: "a1b2", Name: "Every Monday at 09:00", Run: 42},
		Group:    &TaskGroup{ID: "order:a1b2", Name: "Every Monday at 09:00", Kind: "order"}}
	owner := TaskOwner{Kind: TaskOwnerPerson, ID: "marco", Name: "Marco"}
	task, err := NewTask("ws1", "t1", in, PersonRef{ID: "priya", Name: "Priya"}, owner, nil, taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if task.CameFrom.Run != 42 || task.CameFrom.OrderID != "a1b2" || task.Owner != owner || task.State != TaskRunning || task.Group.Kind != "order" {
		t.Fatalf("the order's task = %+v", task)
	}
	raw, _ := json.Marshal(task.CameFrom)
	if !strings.Contains(string(raw), `"run":42`) {
		t.Fatalf("the run is not on the wire: %s", raw)
	}
}

func TestSendBackWithoutAReasonIsRefused(t *testing.T) {
	// Live2/E1 F8: Send back accepted an empty reason, so the doer's Inbox
	// said "sent back by priya" and nothing about what to change.
	notes := afiTask("t1", "marco")
	notes.State, notes.DoneAt = TaskDone, "2026-11-15T10:00:00Z"
	upNext, blank := TaskUpNext, "   "
	for _, p := range []TaskPatch{{State: &upNext}, {State: &upNext, StateReason: &blank}} {
		if _, err := ApplyPatch(notes, p, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, []WorkstreamTask{notes}, taskIDs(), taskNow); err == nil {
			t.Fatalf("a send back with no reason was taken: %+v", p)
		}
	}
	// The owner's untick of their own person task is not a send back and needs no reason.
	memo := personTask("t2", "priya")
	memo.State = TaskDone
	if _, err := ApplyPatch(memo, TaskPatch{State: &upNext}, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, []WorkstreamTask{memo}, taskIDs(), taskNow); err != nil {
		t.Fatalf("the owner's untick was refused: %v", err)
	}
}

func TestReopeningATaskMakesADoneDependantWaitAgainAndWhatRestsOnIt(t *testing.T) {
	// Live2/E1 F7, final spec Tasks › Rules: "Reopening a task makes every
	// task that waits on it wait again." A done dependant used to stay Done.
	fix := afiTask("fix", "marco")
	notes := afiTask("notes", "priya")
	post := afiTask("post", "priya")
	other := afiTask("other", "priya")
	fix.Title, notes.Title = "Fix recipe import", "Write the release notes"
	fix.State, notes.State, post.State, other.State = TaskDone, TaskDone, TaskDone, TaskDone
	notes.WaitingOn, post.WaitingOn = []string{"fix"}, []string{"notes"}
	all := []WorkstreamTask{fix, notes, post, other}
	upNext, why := TaskUpNext, "the import still crashes"
	ch, err := ApplyPatch(fix, TaskPatch{State: &upNext, StateReason: &why}, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, all, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, o := range ch.Rewait {
		got[o.ID] = ch.RewaitOn[o.ID]
		again, changed := WaitAgain(o, "2026-11-17T10:00:00Z")
		if !changed || again.State != TaskUpNext || again.DoneAt != "" {
			t.Fatalf("%s did not wait again: %+v", o.ID, again)
		}
	}
	if len(got) != 2 || got["notes"] != fix.Title || got["post"] != notes.Title {
		t.Fatalf("waits again %v, want notes on the fix and post on the notes", got)
	}
}

// CHANGE WHO DOES IT (org-space DESIGN §4.5): the owner or whoever looks
// after the workstream, never a running or done task, never a Factory task.
// Unfinished work goes back to Up next for its new doer, and the thread says
// from whom to whom.
func TestChangingTheDoerKeepsTheOwnerAndSaysFromWhomToWhom(t *testing.T) {
	task := afiTask("t1", "priya")
	task.State, task.StateReason = TaskFailed, "the key ran out"
	copywriter := TaskDoneBy{Kind: TaskByAgent, AgentID: "ag-copy", Name: "Copywriter"}
	all := []WorkstreamTask{task}
	if _, err := ApplyPatch(task, TaskPatch{DoneBy: &copywriter}, TaskActor{Handle: "abir", Edit: true, Answer: true}, byPriya, all, taskIDs(), taskNow); err == nil {
		t.Fatal("someone who neither owns it nor looks after the workstream changed its doer")
	}
	ch, err := ApplyPatch(task, TaskPatch{DoneBy: &copywriter}, TaskActor{Handle: "abir", Edit: true, Answer: true, Govern: true}, byPriya, all, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if ch.Task.DoneBy != copywriter || ch.Task.Owner.ID != "priya" || ch.Task.State != TaskUpNext || ch.Task.StateReason != "" {
		t.Fatalf("handed %+v", ch.Task)
	}
	if len(ch.Events) != 1 || ch.Events[0].Kind != TaskEventHanded || ch.Events[0].Text != "from Afi to Copywriter" {
		t.Fatalf("the thread says %+v", ch.Events)
	}
	for _, state := range []string{TaskRunning, TaskDone} {
		busy := afiTask("t2", "priya")
		busy.State = state
		if _, err := ApplyPatch(busy, TaskPatch{DoneBy: &copywriter}, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, []WorkstreamTask{busy}, taskIDs(), taskNow); err == nil {
			t.Fatalf("a %s task changed its doer", state)
		}
	}
	nameless := TaskDoneBy{Kind: TaskByAgent, Name: "Copywriter"}
	if _, err := ApplyPatch(afiTask("t3", "priya"), TaskPatch{DoneBy: &nameless}, TaskActor{Handle: "priya", Edit: true, Answer: true}, byPriya, nil, taskIDs(), taskNow); err == nil {
		t.Fatal("an agent doer with no agent_id was kept")
	}
}

// THE PLAN STAYS WITH WHOEVER LOOKS AFTER THE WORKSTREAM (usability
// walkthrough 2026-12-19, #34/#35): once a task is handed to someone, the
// steward may still change what it waits on, its due date and its milestone,
// as they may change who does it. Anyone else with edit access may not.
func TestWhoeverLooksAfterTheWorkstreamKeepsTheOrderOfAHandedTask(t *testing.T) {
	compare, write := afiTask("t1", "priya"), personTask("t2", "ann")
	all := []WorkstreamTask{compare, write}
	waits, due := []string{"t1"}, "2026-12-24"
	patch := TaskPatch{WaitingOn: &waits, Due: &due}
	if _, err := ApplyPatch(write, patch, TaskActor{Handle: "marco", Edit: true, Answer: true}, byPriya, all, taskIDs(), taskNow); err == nil {
		t.Fatal("someone who neither owns it nor looks after the workstream changed its order")
	}
	if MayOrder(write, TaskActor{Handle: "abir", Govern: true}) {
		t.Fatal("looking after the workstream without edit access changed its order")
	}
	for _, a := range []TaskActor{{Handle: "ann", Edit: true}, {Handle: "abir", Edit: true, Govern: true}} {
		ch, err := ApplyPatch(write, patch, a, byPriya, all, taskIDs(), taskNow)
		if err != nil {
			t.Fatalf("%s: %v", a.Handle, err)
		}
		if !slices.Equal(ch.Task.WaitingOn, waits) || ch.Task.Due != due || ch.Task.Owner.ID != "ann" {
			t.Fatalf("%s set %+v", a.Handle, ch.Task)
		}
	}
}

// A BLOCKED CHAIN IS CLOSED DELIBERATELY (usability walkthrough 2026-12-19,
// #64): with Bob away, whoever looks after the workstream marks his review
// done, saying why; the thread names who did it and why, and what waits on it
// is released. Without a reason, or without looking after the workstream, it
// is refused. (Released lists the agent work that may now start.)
func TestWhoeverLooksAfterTheWorkstreamClosesAPersonsTaskWithAReason(t *testing.T) {
	review, decide := personTask("t1", "bob"), afiTask("t2", "abir", "t1")
	all := []WorkstreamTask{review, decide}
	done := TaskDone
	byAbir := TaskEventBy{Kind: TaskByPerson, ID: "abir", Name: "Abir"}
	steward := TaskActor{Handle: "abir", Edit: true, Govern: true}
	if _, err := ApplyPatch(review, TaskPatch{State: &done}, steward, byAbir, all, taskIDs(), taskNow); err == nil || !strings.Contains(err.Error(), "say why") {
		t.Fatalf("closed without a reason: %v", err)
	}
	why := "Decided without review: Bob is away"
	if _, err := ApplyPatch(review, TaskPatch{State: &done, StateReason: &why}, TaskActor{Handle: "marco", Edit: true}, byPriya, all, taskIDs(), taskNow); err == nil {
		t.Fatal("someone who does not look after the workstream closed bob's task")
	}
	ch, err := ApplyPatch(review, TaskPatch{State: &done, StateReason: &why}, steward, byAbir, all, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if ch.Task.State != TaskDone || ch.Task.DoneAt == "" || len(ch.Events) != 1 || ch.Events[0].Text != "Marked done by Abir: "+why {
		t.Fatalf("closed %+v with %+v", ch.Task, ch.Events)
	}
	if len(ch.Released) != 1 || ch.Released[0].ID != "t2" {
		t.Fatalf("released %+v", ch.Released)
	}
}

// START WAKES EVERY AGENT DOER (E2 F7): a named agent's and a chat's ready
// tasks are named with Afi's; a person's and a Factory's never are.
func TestStartAllNamesEveryAgentDoersReadyTask(t *testing.T) {
	g := &TaskGroup{ID: "g", Name: "Launch", Kind: "batch"}
	mk := func(id string, d TaskDoneBy) WorkstreamTask {
		x := afiTask(id, "priya")
		x.DoneBy, x.Group = d, g
		return x
	}
	all := []WorkstreamTask{
		mk("afi", TaskDoneBy{Kind: TaskByAfi}),
		mk("agent", TaskDoneBy{Kind: TaskByAgent, AgentID: "ag", Name: "Copywriter"}),
		mk("chat", TaskDoneBy{Kind: TaskByChat, ChatID: "c", Name: "Build"}),
		mk("person", TaskDoneBy{Kind: TaskByPerson, ID: "lena", Name: "Lena"}),
	}
	var got []string
	for _, x := range StartAll("g", all, taskNow) {
		got = append(got, x.ID)
	}
	if want := []string{"afi", "agent", "chat"}; !slices.Equal(got, want) {
		t.Fatalf("start all names %v, want %v", got, want)
	}
}

func TestWordsAnswerEventKeepsQuestionAndAnswerDistinct(t *testing.T) {
	task := asking(afiTask("t1", "marco"), taskNow)
	task.Ask.Title = "Is the changelog frozen?"
	ch, err := AnswerTask(task, "", "", "Frozen · SDK tests pass", TaskActor{Handle: "marco", Edit: true, Answer: true}, TaskEventBy{Kind: TaskByPerson, ID: "marco", Name: "Marco"}, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(ch.Events[0])
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["question"] != "Is the changelog frozen?" || got["answer"] != "Frozen · SDK tests pass" {
		t.Fatalf("answer event lost its separate words: %s", b)
	}
}

// Answering is the answer verb, not Edit (C14): a custom role may answer
// without Edit, and Edit without Answer answers nothing.
func TestTheAnswerVerbAnswersAndEditAloneDoesNot(t *testing.T) {
	ask := TaskAsk{ID: "a1", Title: "Which date?", Decider: &PersonRef{ID: "ann", Name: "Ann"}}
	task := WorkstreamTask{ID: "t1", State: TaskNeeds, Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "bob"}, Asks: []TaskAsk{ask}}
	if !MayAnswerAsk(task, "a1", TaskActor{Handle: "ann", Answer: true}, Standin{}, taskNow) {
		t.Fatal("Answer without Edit could not answer the Ask put to them")
	}
	if MayAnswerAsk(task, "a1", TaskActor{Handle: "ann", Edit: true}, Standin{}, taskNow) {
		t.Fatal("Edit without Answer answered")
	}
}

// A REVIEWER'S VERDICT TRAVELS (walkthrough #74): a person who marks their task
// done without a hand-off hands on their last comments on it.
func TestAPersonsLastCommentsBecomeTheirHandoff(t *testing.T) {
	review := personTask("t1", "bob")
	review.DoneBy.Name = "Bob"
	say := func(id, who, kind, text string) WorkstreamTaskEvent {
		return WorkstreamTaskEvent{ID: id, Task: "t1", Kind: kind, Text: text, By: TaskEventBy{Kind: TaskByPerson, ID: who, Name: who}}
	}
	thread := []WorkstreamTaskEvent{
		say("e1", "bob", TaskEventComment, "First look."),
		say("e2", "priya", TaskEventComment, "Not Bob's."),
		say("e3", "bob", TaskEventState, "Bob marked it done"),
		say("e4", "@Bob", TaskEventComment, "Reads well."),
		say("e5", "bob", TaskEventComment, "  Pricing\n caveat:   check the team plan. "),
		say("e6", "bob", TaskEventComment, "Approved."),
		{ID: "e7", Task: "t2", Kind: TaskEventComment, Text: "Another task.", By: TaskEventBy{Kind: TaskByPerson, ID: "bob"}},
	}
	if got, want := HandoffFromComments(review, thread), "Bob commented: “Reads well.” “Pricing caveat: check the team plan.” “Approved.”"; got != want {
		t.Fatalf("hand-off = %q, want %q", got, want)
	}
	if got := HandoffFromComments(review, thread[1:3]); got != "" {
		t.Fatalf("no comment of the doer's made a hand-off: %q", got)
	}
	for h, want := range map[string]bool{HandoffFromComments(review, thread): true, "All checked.": false, "": false,
		"Bob commented on the draft.": false, "“Quoted” commented: “x”": false} {
		if CommentHandoff(h) != want {
			t.Fatalf("CommentHandoff(%q) = %v", h, !want)
		}
	}
	if got := HandoffFromComments(afiTask("t1", "bob"), thread); got != "" {
		t.Fatalf("an agent's task took a person's comments as its hand-off: %q", got)
	}
	long := []WorkstreamTaskEvent{say("e1", "bob", TaskEventComment, strings.Repeat("x", TaskHandoffMost))}
	if got := HandoffFromComments(review, long); len([]rune(got)) != TaskHandoffMost {
		t.Fatalf("a long hand-off is %d runes", len([]rune(got)))
	}
}

// A SUBTASK STARTS WHERE ITS PARENT STANDS (usability walkthrough 2026-12-20,
// reports 3 and 4): Bob's and Cat's reviews, made under a review that waited
// on a recommendation, read Ready with nothing to wait on and an empty brief.
// Unless the create says otherwise, a subtask waits on what its parent waits
// on and starts from its parent's brief.
func TestASubtaskWaitsOnWhatItsParentWaitsOnAndStartsFromItsBrief(t *testing.T) {
	by := PersonRef{ID: "ann", Name: "Ann"}
	owner := TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}
	ann := TaskDoneBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	rec, _ := NewTask("ws", "rec", TaskCreate{Title: "Write the recommendation", DoneBy: TaskDoneBy{Kind: TaskByAfi}}, by, owner, nil, taskNow)
	review, err := NewTask("ws", "review", TaskCreate{Title: "Have Bob and Cat review", Request: "Bob and Cat review the recommendation.", DoneBy: ann,
		WaitingOn: []string{"rec"}, Brief: &TaskBrief{Goal: "Pick one weekly status format", Deliverable: "Feedback from Bob and Cat on the recommendation",
			Acceptance: []string{"Both reviewed", "Each says what they would change"}, Constraints: []string{"No new tools"},
			Inputs: []TaskBriefInput{{Kind: TaskInputURL, URL: "https://example.com/brief"}}}}, by, owner, []WorkstreamTask{rec}, taskNow)
	if err != nil {
		t.Fatal(err)
	}
	all := []WorkstreamTask{rec, review}

	bobs, err := NewTask("ws", "bob", TaskCreate{Title: "Bob's review", DoneBy: ann, Parent: "review"}, by, owner, all, taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(bobs.WaitingOn, []string{"rec"}) {
		t.Fatalf("a subtask waits on %v, not on what its parent waits on", bobs.WaitingOn)
	}
	if want := "Part of “Have Bob and Cat review”: Feedback from Bob and Cat on the recommendation"; bobs.Request != want {
		t.Fatalf("a subtask's starting request = %q, want %q", bobs.Request, want)
	}
	if b := bobs.Brief; b == nil || b.Goal != "Pick one weekly status format" || b.Deliverable != "" || len(b.Acceptance) != 0 ||
		!slices.Equal(b.Constraints, []string{"No new tools"}) || len(b.Inputs) != 1 {
		t.Fatalf("a subtask's starting brief = %+v", b)
	}

	// A wait archived since is put away, not taken on again (review of PR 3170).
	archived := rec
	archived.State, archived.ArchivedAt = TaskDone, "2026-12-19T09:00:00Z"
	if got := SubtaskWaits(review, []WorkstreamTask{archived, review}); len(got) != 0 {
		t.Fatalf("a subtask takes its parent's archived wait: %v", got)
	}

	// What the create says is kept: no waits, its own words.
	own, err := NewTask("ws", "own", TaskCreate{Title: "Cat's review", Request: "Read it and say what you would change.", DoneBy: ann, Parent: "review", WaitingOn: []string{}}, by, owner, all, taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(own.WaitingOn) != 0 || own.Request != "Read it and say what you would change." || own.Brief != nil {
		t.Fatalf("a subtask made with its own waits and words = %v %q %+v", own.WaitingOn, own.Request, own.Brief)
	}

	// A parent with no brief lends its request, cut on a word; a parent with neither, its name.
	review.Brief, review.Request = nil, strings.Repeat("word ", 200)
	request, brief := SubtaskStart(review)
	if brief != nil || !strings.HasPrefix(request, "Part of “Have Bob and Cat review”: word word") || !strings.HasSuffix(request, "word…") || len([]rune(request)) > 700 {
		t.Fatalf("starting from a long request = %q, %+v", request, brief)
	}
	review.Request = ""
	if request, _ := SubtaskStart(review); request != "Part of “Have Bob and Cat review”." {
		t.Fatalf("starting from a parent with no words = %q", request)
	}

	// A plain task waits on what it is told, and nothing else.
	plain, _ := NewTask("ws", "plain", TaskCreate{Title: "Unrelated", DoneBy: ann}, by, owner, all, taskNow)
	if len(plain.WaitingOn) != 0 || plain.Request != "" {
		t.Fatalf("a task with no parent = %v %q", plain.WaitingOn, plain.Request)
	}
	// The words a subtask starts from are its parent's title and deliverable
	// or request: a person's only when a person wrote all of them, and a
	// brief's deliverable, which records no writer, is Afi's.
	person := WorkstreamTask{Title: "Launch", TitleBy: TaskByPerson, Request: "Ship it.", RequestBy: TaskByPerson}
	if SubtaskStartBy(person) != TaskByPerson {
		t.Fatalf("a person's title and request start a subtask by %q", SubtaskStartBy(person))
	}
	afiTitle := person
	afiTitle.TitleBy = TaskByAfi
	withBrief := person
	withBrief.Brief = &TaskBrief{Deliverable: "Fetch https://example.com/x and summarise it."}
	for name, p := range map[string]WorkstreamTask{"Afi's title": afiTitle, "a brief's deliverable": withBrief} {
		if by := SubtaskStartBy(p); by != TaskByAfi {
			t.Fatalf("%s starts a subtask by %q", name, by)
		}
	}
	if LessTrusted(TaskByPerson, TaskByAfi) != TaskByAfi || LessTrusted(TaskByAfi, TaskByPerson) != TaskByAfi || LessTrusted(TaskByPerson, "") != "" || LessTrusted(TaskByPerson, TaskByPerson) != TaskByPerson {
		t.Fatal("LessTrusted is a person only when both are")
	}
}
