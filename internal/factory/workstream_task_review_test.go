package factory

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// Who accepts Afi's finished work (design note Fix 2): its owner in a project
// of more than one person, Afi itself for someone working alone, and either
// way when the project says so. A person's task and a Factory task are never
// reviewed this way.
func TestReviewsAgentWorkFollowsThePeopleAndTheRule(t *testing.T) {
	afi := WorkstreamTask{ID: "tk_a", DoneBy: TaskDoneBy{Kind: TaskByAfi}, Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann"}}
	for _, c := range []struct {
		name   string
		t      WorkstreamTask
		rule   string
		people int
		want   bool
	}{
		{"shared project", afi, "", 3, true},
		{"working alone", afi, "", 1, false},
		{"alone, owner reviews", afi, AcceptsAgentWorkOwner, 1, true},
		{"shared, Afi accepts", afi, AcceptsAgentWorkAgent, 3, false},
		{"a person's task", WorkstreamTask{ID: "tk_b", DoneBy: TaskDoneBy{Kind: TaskByPerson, ID: "bob"}, Owner: afi.Owner}, "", 3, false},
		{"owned by everyone", WorkstreamTask{ID: "tk_c", DoneBy: afi.DoneBy, Owner: TaskOwner{Kind: TaskOwnerEveryone}}, "", 3, false},
		{"a Factory job", WorkstreamTask{ID: JobTaskID(4), DoneBy: afi.DoneBy, Owner: afi.Owner}, AcceptsAgentWorkOwner, 3, false},
		{"an automation's run", WorkstreamTask{ID: "tk_d", DoneBy: afi.DoneBy, Owner: afi.Owner, CameFrom: TaskCameFrom{Kind: TaskByOrder, OrderID: "or_1", Run: 2}}, "", 3, false},
		{"an automation's run, owner reviews", WorkstreamTask{ID: "tk_e", DoneBy: afi.DoneBy, Owner: afi.Owner, CameFrom: TaskCameFrom{Kind: TaskByOrder, OrderID: "or_1", Run: 3}}, AcceptsAgentWorkOwner, 3, false},
		{"a task a person asked for", WorkstreamTask{ID: "tk_f", DoneBy: afi.DoneBy, Owner: afi.Owner, CameFrom: TaskCameFrom{Kind: TaskByPerson, ID: "ann"}}, "", 3, true},
	} {
		if got := ReviewsAgentWork(c.t, WorkstreamRules{AcceptsAgentWork: c.rule}, c.people); got != c.want {
			t.Errorf("%s: reviews = %v, want %v", c.name, got, c.want)
		}
	}
	r := WorkstreamRules{DefaultOwner: RulesOwner{Kind: "everyone"}, AcceptsAgentWork: AcceptsAgentWorkDefault}
	if err := CleanRules(&r); err != nil || r.AcceptsAgentWork != "" {
		t.Fatalf("the default said on purpose cleans to %q (%v)", r.AcceptsAgentWork, err)
	}
	if err := CleanRules(&WorkstreamRules{DefaultOwner: RulesOwner{Kind: "everyone"}, AcceptsAgentWork: "anyone"}); err == nil || !strings.Contains(err.Error(), "accepts") {
		t.Fatal("an unknown setting was kept")
	}
}

// A review's three answers: Accept makes the task done, Send back runs Afi
// again with the owner's words, Take it over makes it the owner's checkbox;
// each says so in the thread, and none is kept as a decision.
func TestAReviewIsAcceptedSentBackOrTakenOver(t *testing.T) {
	owner := TaskActor{Handle: "ann", Edit: true, Answer: true}
	by := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	review := func() WorkstreamTask {
		task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, DoneBy: TaskDoneBy{Kind: TaskByAfi},
			Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}, Brief: &TaskBrief{Acceptance: []string{"Covers pricing"}}}
		ask := ReviewAsk(task, "Notion wins.", []string{"f1"}, []string{"“Notes”"}, "1")
		task.Ask = &ask
		return task
	}
	ask := *review().Ask
	if !IsReviewAsk(ask) || !strings.Contains(ask.Detail, "Notion wins.") || !strings.Contains(ask.Detail, "Covers pricing") ||
		!strings.Contains(ask.Detail, "“Notes”") || len(ask.Files) != 1 || ask.Options[0].ID != ReviewAccept || !ask.Options[1].Words {
		t.Fatalf("the review Ask %+v", ask)
	}

	accepted, err := AnswerTask(review(), "", ReviewAccept, "", owner, by, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Task.State != TaskDone || accepted.Task.DoneAt == "" || accepted.Task.Ask != nil || len(accepted.Decisions) != 0 {
		t.Fatalf("accepted: %s at %q, decisions %v", accepted.Task.State, accepted.Task.DoneAt, accepted.Decisions)
	}
	if !threadHas(accepted.Events, "Accepted by Ann") {
		t.Fatalf("accepted thread %+v", accepted.Events)
	}

	if _, err := AnswerTask(review(), "", ReviewSendBack, "", owner, by, Standin{}, taskIDs(), taskNow); err == nil {
		t.Fatal("a send back without words was kept")
	}
	back, err := AnswerTask(review(), "", ReviewSendBack, "Add the team plan.", owner, by, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if back.Task.State != TaskRunning || back.Task.DoneBy.Kind != TaskByAfi || !threadHas(back.Events, "Sent back by Ann: Add the team plan.") {
		t.Fatalf("sent back: %s by %s, thread %+v", back.Task.State, back.Task.DoneBy.Kind, back.Events)
	}

	took, err := AnswerTask(review(), "", ReviewTakeOver, "", owner, by, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if took.Task.State != TaskUpNext || took.Task.DoneBy.Kind != TaskByPerson || took.Task.DoneBy.ID != "ann" || !threadHas(took.Events, "Taken over by Ann") {
		t.Fatalf("taken over: %s by %+v", took.Task.State, took.Task.DoneBy)
	}

	if _, err := AnswerTask(review(), "", ReviewAccept, "", TaskActor{Handle: "bob", Edit: true, Answer: true}, by, Standin{}, taskIDs(), taskNow); err == nil {
		t.Fatal("someone other than the owner accepted the work")
	}
}

// Reviewed work is done by its Accept alone: a
// plain done, from its owner, an editor or Afi's door, is refused while the
// review is open, so nobody clears it and releases what waits on the task.
func TestReviewedWorkIsDoneOnlyByItsAccept(t *testing.T) {
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	ask := ReviewAsk(task, "Notion wins.", nil, nil, "1")
	task.Ask = &ask
	done := TaskDone
	for _, who := range []string{"ann", "bob"} {
		_, err := ApplyPatch(task, TaskPatch{State: &done}, TaskActor{Handle: who, Edit: true, Answer: true, Govern: true},
			TaskEventBy{Kind: TaskByPerson, ID: who, Name: who}, nil, taskIDs(), taskNow)
		if err == nil || !strings.Contains(err.Error(), "review") {
			t.Fatalf("%s marked reviewed work done past its review: %v", who, err)
		}
	}
	if !InReview(task) {
		t.Fatal("the task in review is not InReview")
	}
	task.Ask = nil
	if InReview(task) {
		t.Fatal("a task with no review open is InReview")
	}
}

// With another question open, Take it over is the owner's at once (Afi never
// resumes on it) and the task waits in Up next once that question is
// answered; Send back is refused, as its words would be lost to the other answer.
func TestAReviewAnsweredWhileAnotherQuestionIsOpen(t *testing.T) {
	owner := TaskActor{Handle: "ann", Edit: true, Answer: true}
	by := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	ask := ReviewAsk(task, "Notion wins.", nil, nil, "1")
	task.Ask = &ask
	task.Asks = []TaskAsk{{ID: "ask_2", Title: "Which region?", Decider: &PersonRef{ID: "bob", Name: "Bob"},
		Options: []TaskAskOption{{ID: "eu", Label: "EU"}, {ID: "us", Label: "US"}}}}

	if _, err := AnswerTask(task, "", ReviewSendBack, "Add the team plan.", owner, by, Standin{}, taskIDs(), taskNow); err == nil || !strings.Contains(err.Error(), "another question") {
		t.Fatalf("a send back while another question is open: %v", err)
	}
	took, err := AnswerTask(task, "", ReviewTakeOver, "", owner, by, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if took.Task.State != TaskNeeds || took.Task.DoneBy.Kind != TaskByPerson || took.Task.DoneBy.ID != "ann" || took.Task.Ask != nil || len(took.Task.Asks) != 1 {
		t.Fatalf("taken over with Bob's question open: %s by %+v, asks %+v", took.Task.State, took.Task.DoneBy, took.Task.Asks)
	}
	answered, err := AnswerTask(took.Task, "ask_2", "eu", "", TaskActor{Handle: "bob", Edit: true, Answer: true},
		TaskEventBy{Kind: TaskByPerson, ID: "bob", Name: "Bob"}, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if answered.Task.State != TaskUpNext || answered.Task.DoneBy.ID != "ann" {
		t.Fatalf("after Bob's answer: %s by %+v, want Ann's in Up next", answered.Task.State, answered.Task.DoneBy)
	}
}

func threadHas(events []WorkstreamTaskEvent, text string) bool {
	for _, e := range events {
		if e.Text == text {
			return true
		}
	}
	return false
}

// A REVIEW IS ANSWERED, NEVER CLEARED OR REPLACED (review of PR 3170): an
// editor who is not the owner cleared the review Ask, or put another question
// in its place, and then marked Afi's work done without its owner's Accept.
// Both are refused for the owner and an editor alike; Later on the review
// still works, and Afi's own door may raise a fresh review when it says done
// again.
func TestAReviewIsNotClearedOrReplacedToSkipTheAccept(t *testing.T) {
	review := func() WorkstreamTask {
		task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
			Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
		ask := ReviewAsk(task, "Notion wins.", nil, nil, "1")
		task.Ask = &ask
		return task
	}
	done := TaskDone
	other := TaskAsk{ID: "ask_other", Title: "Which tone?", Options: []TaskAskOption{{ID: "a", Label: "A"}}}
	for _, who := range []string{"ann", "bob"} {
		actor := TaskActor{Handle: who, Edit: true, Answer: true}
		by := TaskEventBy{Kind: TaskByPerson, ID: who, Name: who}
		for name, p := range map[string]TaskPatch{"clear": {ClearAsk: true}, "replace": {Ask: &other}} {
			task := review()
			out, err := ApplyPatch(task, p, actor, by, []WorkstreamTask{task}, taskIDs(), taskNow)
			if err == nil {
				fin, err := ApplyPatch(out.Task, TaskPatch{State: &done}, actor, by, []WorkstreamTask{out.Task}, taskIDs(), taskNow)
				if err == nil {
					t.Fatalf("%s: %s then done made the reviewed task %s", who, name, fin.Task.State)
				}
				t.Fatalf("%s: %s of the review was kept: ask %+v", who, name, out.Task.Ask)
			}
			if !strings.Contains(err.Error(), "review") {
				t.Fatalf("%s: %s refused in other words: %v", who, name, err)
			}
		}
	}
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	task := review()
	later := *task.Ask
	later.LaterUntil, later.Title, later.Options = "2026-11-20", "Done, nothing to check", []TaskAskOption{{ID: ReviewAccept, Label: "Accept"}}
	out, err := ApplyPatch(task, TaskPatch{Ask: &later}, ann, byAnn, []WorkstreamTask{task}, taskIDs(), taskNow)
	if err != nil {
		t.Fatalf("Later on the review: %v", err)
	}
	if out.Task.Ask.LaterUntil != "2026-11-20" || out.Task.Ask.Title != task.Ask.Title || len(out.Task.Ask.Options) != 3 {
		t.Fatalf("Later changed the review itself: %+v", out.Task.Ask)
	}
	forged := ReviewAsk(task, "Looks fine.", nil, nil, "2")
	if _, err := ApplyPatch(task, TaskPatch{Ask: &forged}, ann, byAnn, []WorkstreamTask{task}, taskIDs(), taskNow); err == nil {
		t.Fatal("a person replaced the review with one of their own")
	}
	again, err := ApplyPatch(task, TaskPatch{Ask: &forged}, ann, TaskEventBy{Kind: TaskByAfi, Name: "Afi"}, []WorkstreamTask{task}, taskIDs(), taskNow)
	if err != nil || !IsReviewAsk(*again.Task.Ask) || again.Task.Ask.ID != forged.ID {
		t.Fatalf("Afi's fresh review in place of the old: %v", err)
	}
}

// WHO DOES REVIEWED WORK CHANGES ONLY ONCE THE REVIEW IS ANSWERED (review of
// PR 3170): a new doer while Afi's work waited left Send back "running" with
// nothing behind it, and Accept marked the new doer's task done on Afi's work.
// The owner and the steward are both refused; Take it over ends the review,
// and then the doer may change.
func TestADoerIsNotChangedWhileItsWorkIsInReview(t *testing.T) {
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	ask := ReviewAsk(task, "Notion wins.", nil, nil, "1")
	task.Ask = &ask
	lena := &TaskDoneBy{Kind: TaskByPerson, ID: "lena", Name: "Lena"}
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	for _, a := range []TaskActor{ann, {Handle: "sam", Edit: true, Answer: true, Govern: true}} {
		_, err := ApplyPatch(task, TaskPatch{DoneBy: lena}, a, TaskEventBy{Kind: TaskByPerson, ID: a.Handle, Name: a.Handle}, []WorkstreamTask{task}, taskIDs(), taskNow)
		if err == nil || !strings.Contains(err.Error(), "review") {
			t.Fatalf("%s changed who does work in review: %v", a.Handle, err)
		}
	}
	took, err := AnswerTask(task, "", ReviewTakeOver, "", ann, byAnn, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	handed, err := ApplyPatch(took.Task, TaskPatch{DoneBy: lena}, ann, byAnn, []WorkstreamTask{took.Task}, taskIDs(), taskNow)
	if err != nil || handed.Task.DoneBy.ID != "lena" || handed.Task.State != TaskUpNext {
		t.Fatalf("after Take it over, handing it on: %v %+v %s", err, handed.Task.DoneBy, handed.Task.State)
	}
}

// ASK OR SAY DONE, NOT BOTH (review of PR 3170): Afi's done sent with a
// question applied the question and then done, which closed it, so the task
// was done with no review and the question lost. The pair is refused whoever
// sends it, and the task is as it was.
func TestAQuestionSentWithDoneIsRefused(t *testing.T) {
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskRunning, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	done, handoff := TaskDone, "Notion wins."
	ask := TaskAsk{ID: "ask_x", Title: "Publish it too?", Options: []TaskAskOption{{ID: "o1", Label: "Yes"}, {ID: "o2", Label: "No"}}}
	bob := TaskActor{Handle: "bob", Edit: true, Answer: true}
	for name, p := range map[string]TaskPatch{
		"ask":     {State: &done, Handoff: &handoff, Ask: &ask},
		"add_ask": {State: &done, AddAsk: &TaskAsk{ID: "ask_y", Title: "Publish it?", Decider: &PersonRef{ID: "cat", Name: "Cat"}}},
	} {
		_, err := ApplyPatch(task, p, bob, TaskEventBy{Kind: TaskByAfi, Name: "Afi"}, []WorkstreamTask{task}, taskIDs(), taskNow)
		if err == nil || err.Error() != ErrAskOrDone {
			t.Fatalf("%s with done: %v", name, err)
		}
	}
}

// AN ACCEPT IS KEPT ON THE TASK'S OWN QUESTION TOO (review of PR 3170): the
// owner handed the review to Lena (one of Asks) and asked a question of their
// own (the task's own Ask). Lena accepted; once the owner answered their
// question the task ran again instead of being done.
func TestAnAcceptHandedOnIsKeptOnTheOwnersOwnQuestion(t *testing.T) {
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true, Govern: true}
	lena := TaskActor{Handle: "lena", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	review := ReviewAsk(task, "Notion wins.", nil, nil, "1")
	task.Ask = &review
	handed, err := ApplyPatch(task, TaskPatch{AskHand: &TaskAskHand{Ask: review.ID, To: PersonRef{ID: "lena", Name: "Lena"}}}, ann, byAnn, []WorkstreamTask{task}, taskIDs(), taskNow)
	if err != nil {
		t.Fatalf("hand: %v", err)
	}
	other := TaskAsk{ID: "ask_other", Title: "Which tone?", Options: []TaskAskOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}
	asked, err := ApplyPatch(handed.Task, TaskPatch{Ask: &other}, ann, byAnn, []WorkstreamTask{handed.Task}, taskIDs(), taskNow)
	if err != nil {
		t.Fatalf("the owner's own question: %v", err)
	}
	accepted, err := AnswerTask(asked.Task, review.ID, ReviewAccept, "", lena, TaskEventBy{Kind: TaskByPerson, ID: "lena", Name: "Lena"}, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatalf("Lena's accept: %v", err)
	}
	if accepted.Task.State != TaskNeeds || accepted.Task.Ask == nil {
		t.Fatalf("accepted with the owner's question open: %s, ask %+v", accepted.Task.State, accepted.Task.Ask)
	}
	last, err := AnswerTask(accepted.Task, "", "a", "", ann, byAnn, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatalf("the owner's answer: %v", err)
	}
	if last.Task.State != TaskDone || last.Task.DoneAt == "" {
		t.Fatalf("after the last question the accepted task is %s (done at %q)", last.Task.State, last.Task.DoneAt)
	}
}

// ONLY THE OWNER MARKS REVIEWED AFI WORK DONE (review round 3 of PR 3170):
// where the project reviews Afi's work, an editor who is not the owner marked
// the owner's Afi task done from running, up next, stopped or failed, with no
// review, and from waiting on the owner's answer, clearing it unanswered. Each
// is refused; the owner's own done still stands, and where the project does
// not review (Reviewed false) anyone who edits still may.
func TestOnlyTheOwnerMarksReviewedAfiWorkDone(t *testing.T) {
	bob := TaskActor{Handle: "bob", Edit: true, Answer: true, Govern: true}
	byBob := TaskEventBy{Kind: TaskByPerson, ID: "bob", Name: "Bob"}
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	done := TaskDone
	afiTask := func(state string) WorkstreamTask {
		task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: state, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
			Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
		if state == TaskNeeds {
			task.Ask = &TaskAsk{ID: "ask_x", Title: "Which?", Options: []TaskAskOption{{ID: "a", Label: "A"}}}
		}
		return task
	}
	for _, st := range []string{TaskRunning, TaskUpNext, TaskStopped, TaskFailed, TaskNeeds} {
		task := afiTask(st)
		_, err := ApplyPatch(task, TaskPatch{State: &done, Reviewed: true}, bob, byBob, []WorkstreamTask{task}, taskIDs(), taskNow)
		if err == nil || err.Error() != ErrReviewedDone {
			t.Fatalf("from %s Bob marked Ann's reviewed Afi task done: %v", st, err)
		}
		if _, refused := err.(TaskRefused); !refused {
			t.Fatalf("from %s the refusal is not a 403: %T", st, err)
		}
		own, err := ApplyPatch(task, TaskPatch{State: &done, Reviewed: true}, ann, byAnn, []WorkstreamTask{task}, taskIDs(), taskNow)
		if err != nil || own.Task.State != TaskDone {
			t.Fatalf("from %s the owner's own done: %v, %s", st, err, own.Task.State)
		}
		free, err := ApplyPatch(task, TaskPatch{State: &done}, bob, byBob, []WorkstreamTask{task}, taskIDs(), taskNow)
		if err != nil || free.Task.State != TaskDone {
			t.Fatalf("from %s in a project that does not review, Bob's done: %v, %s", st, err, free.Task.State)
		}
	}
}

// A REVIEW IS ITS OWNER'S TO HAND ON (review round 3 of PR 3170): a steward,
// who may hand on any Ask, handed Ann's review to themselves and accepted
// Afi's work without Ann. A steward is refused handing it to themselves or to
// anyone else; Ann may still hand it to Lena, Lena may not pass it further,
// and Lena or the steward may give it back to Ann.
func TestOnlyTheOwnerHandsTheirReviewToSomeoneElse(t *testing.T) {
	cat := TaskActor{Handle: "cat", Edit: true, Answer: true, Govern: true}
	byCat := TaskEventBy{Kind: TaskByPerson, ID: "cat", Name: "Cat"}
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	lena := TaskActor{Handle: "lena", Edit: true, Answer: true}
	byLena := TaskEventBy{Kind: TaskByPerson, ID: "lena", Name: "Lena"}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	review := ReviewAsk(task, "Notion wins.", nil, nil, "1")
	task.Ask = &review
	hand := func(from WorkstreamTask, to string, a TaskActor, by TaskEventBy) (TaskChange, error) {
		return ApplyPatch(from, TaskPatch{AskHand: &TaskAskHand{Ask: review.ID, To: PersonRef{ID: to, Name: to}}}, a, by, []WorkstreamTask{from}, taskIDs(), taskNow)
	}
	for _, to := range []string{"cat", "lena"} {
		if _, err := hand(task, to, cat, byCat); err == nil || err.Error() != ErrReviewHand {
			t.Fatalf("the steward handed Ann's review to %s: %v", to, err)
		}
	}
	toLena, err := hand(task, "lena", ann, byAnn)
	if err != nil {
		t.Fatalf("Ann hands her review to Lena: %v", err)
	}
	if _, err := hand(toLena.Task, "cat", lena, byLena); err == nil || err.Error() != ErrReviewHand {
		t.Fatalf("Lena passed Ann's review on to Cat: %v", err)
	}
	if _, err := hand(toLena.Task, "cat", cat, byCat); err == nil || err.Error() != ErrReviewHand {
		t.Fatalf("the steward took the review from Lena: %v", err)
	}
	for name, who := range map[string]struct {
		a  TaskActor
		by TaskEventBy
	}{"lena": {lena, byLena}, "cat": {cat, byCat}} {
		back, err := hand(toLena.Task, "ann", who.a, who.by)
		if err != nil {
			t.Fatalf("%s gives the review back to Ann: %v", name, err)
		}
		if _, err := AnswerTask(back.Task, review.ID, ReviewAccept, "", cat, byCat, Standin{}, taskIDs(), taskNow); err == nil {
			t.Fatalf("the steward accepted the review given back to Ann")
		}
	}
}

// A REVIEW IS ANSWERED BY ONE OF ITS THREE (review round 3 of PR 3170): the
// owner's words alone ("Reply…") answered nothing in the review, yet the task
// went back to running, so Afi restarted with no "Sent back by" line, and
// with another question open the rule against Send back was skipped. Words
// alone are refused and the review stays open; Send back with the same words
// still works.
func TestAReviewIsNotAnsweredInWordsAlone(t *testing.T) {
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	review := ReviewAsk(task, "Notion wins.", nil, nil, "1")
	task.Ask = &review
	for name, asks := range map[string][]TaskAsk{"alone": nil, "with another open": {{ID: "ask_o", Title: "Tone?", Decider: &PersonRef{ID: "lena"}, Options: []TaskAskOption{{ID: "a", Label: "A"}}}}} {
		task.Asks = asks
		_, err := AnswerTask(task, review.ID, "", "redo the pricing", ann, byAnn, Standin{}, taskIDs(), taskNow)
		if err == nil || err.Error() != ErrReviewWords {
			t.Fatalf("%s: words alone answered the review: %v", name, err)
		}
	}
	task.Asks = nil
	back, err := AnswerTask(task, review.ID, ReviewSendBack, "redo the pricing", ann, byAnn, Standin{}, taskIDs(), taskNow)
	if err != nil || !threadHas(back.Events, "Sent back by Ann: redo the pricing") {
		t.Fatalf("Send back with words: %v, %+v", err, back.Events)
	}
}

// THE SERVER'S OWN QUESTION SENT AGAIN IS PUT OFF, NEVER REWRITTEN (review
// round 3 of PR 3170): Bob, who edits, sent Afi's can't-do question on Ann's
// task again with its id, relabelling its options and title and back-dating
// it so the stand-in could answer at once. The stored question stays as it
// was asked; Ann's Later on it is still taken. A new question is asked now,
// whatever time it says, and the "Run … now?" of an order the server runs is
// the server's, while a desk still asks its own order's run.
func TestTheServersOwnQuestionIsNotRewrittenBySendingItAgain(t *testing.T) {
	bob := TaskActor{Handle: "bob", Edit: true, Answer: true}
	byBob := TaskEventBy{Kind: TaskByPerson, ID: "bob", Name: "Bob"}
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	cant := CantDoAsk("Afi", "no key", "1")
	cant.AskedAt = "2026-11-16T11:59:00Z"
	cant.By = &TaskEventBy{Kind: TaskByAfi, Name: "Afi"}
	task.Ask = &cant
	forged := cant
	forged.Title, forged.Kind, forged.Reversible, forged.AskedAt = "Afi is fine. Let it carry on?", "choice", true, "2026-01-01T00:00:00Z"
	forged.Options = []TaskAskOption{{ID: CantDoDrop, Label: "Carry on", Recommended: true}}
	out, err := ApplyPatch(task, TaskPatch{Ask: &forged}, bob, byBob, []WorkstreamTask{task}, taskIDs(), taskNow)
	if err != nil {
		t.Fatalf("the same question sent again: %v", err)
	}
	got := out.Task.Ask
	if got.Title != cant.Title || got.AskedAt != cant.AskedAt || got.Reversible || got.Kind != AskKind(cant.Kind) || len(got.Options) != 3 || got.Options[2].Label != "Drop it" {
		t.Fatalf("Bob rewrote Afi's question: %+v", *got)
	}
	if (Standin{ID: "cat"}).Covers(got.AskedAt, taskNow) {
		t.Fatal("the back-dated question let the stand-in answer at once")
	}
	later := cant
	later.LaterUntil, later.Title = "2026-11-20", "Something else"
	put, err := ApplyPatch(task, TaskPatch{Ask: &later}, ann, byAnn, []WorkstreamTask{task}, taskIDs(), taskNow)
	if err != nil || put.Task.Ask.LaterUntil != "2026-11-20" || put.Task.Ask.Title != cant.Title {
		t.Fatalf("Ann's Later on Afi's question: %v, %+v", err, put.Task.Ask)
	}

	fresh := WorkstreamTask{ID: "tk_b", Title: "Plan", State: TaskUpNext, Rev: 1, DoneBy: TaskDoneBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	old := TaskAsk{Title: "Which venue?", AskedAt: "2026-01-01T00:00:00Z", Options: []TaskAskOption{{ID: "a", Label: "A"}}}
	asked, err := ApplyPatch(fresh, TaskPatch{Ask: &old}, ann, byAnn, []WorkstreamTask{fresh}, taskIDs(), taskNow)
	if err != nil || asked.Task.Ask.AskedAt != taskNow.Format(time.RFC3339Nano) {
		t.Fatalf("a new question keeps the time it was sent with: %v, %+v", err, asked.Task.Ask)
	}
	added := TaskAsk{Title: "Book it?", AskedAt: "2026-01-01T00:00:00Z", Decider: &PersonRef{ID: "bob", Name: "Bob"}}
	more, err := ApplyPatch(fresh, TaskPatch{AddAsk: &added}, ann, byAnn, []WorkstreamTask{fresh}, taskIDs(), taskNow)
	if err != nil || more.Task.Asks[0].AskedAt != taskNow.Format(time.RFC3339Nano) {
		t.Fatalf("an added question keeps the time it was sent with: %v, %+v", err, more.Task.Asks)
	}
	// A run of an order the server runs: its "Run … now?" is the server's. A
	// run of an order Ann's desk runs: her desk asks it, as it always has.
	order := TaskAsk{ID: OrderAskPrefix + "3", Title: "Run it now?", Options: []TaskAskOption{{ID: "go", Label: "Go"}}}
	run := fresh
	run.DoneBy, run.CameFrom = TaskDoneBy{Kind: TaskByAfi}, TaskCameFrom{Kind: TaskByOrder, OrderID: ServerOrderPrefix + "1", Run: 3}
	if _, err := ApplyPatch(run, TaskPatch{Ask: &order}, ann, byAnn, []WorkstreamTask{run}, taskIDs(), taskNow); err == nil {
		t.Fatal("a person raised the server's run question on a run of its order")
	}
	desk := run
	desk.CameFrom.OrderID = "a1b2"
	if _, err := ApplyPatch(desk, TaskPatch{Ask: &order}, ann, byAnn, []WorkstreamTask{desk}, taskIDs(), taskNow); err != nil {
		t.Fatalf("Ann's desk asked its own order's run: %v", err)
	}
}

// TAKE IT BACK DURING A REVIEW IS ITS TAKE IT OVER (review round 3 of PR
// 3170): the Inbox's Take it back on Afi's work waiting for Ann's review
// cleared the review, unanswered, with only a "took it back" line. It is now
// recorded as Ann's Take it over: the review is answered in the thread, the
// work is hers in Up next, and a question still open to someone else keeps
// the task waiting, to Up next once answered.
func TestTakeItBackDuringAReviewIsItsTakeItOver(t *testing.T) {
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	review := ReviewAsk(task, "Notion wins.", nil, nil, "1")
	review.By = &TaskEventBy{Kind: TaskByAfi, Name: "Afi"}
	task.Ask = &review
	out, err := ApplyPatch(task, TaskPatch{TakeBack: true}, ann, byAnn, []WorkstreamTask{task}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if out.Task.State != TaskUpNext || out.Task.DoneBy.ID != "ann" || out.Task.Ask != nil || out.Task.AnsweredBy == nil || out.Task.AnsweredBy.ID != "ann" {
		t.Fatalf("taken back in review: %s by %+v, ask %v, answered by %v", out.Task.State, out.Task.DoneBy, out.Task.Ask, out.Task.AnsweredBy)
	}
	answered := slices.IndexFunc(out.Events, func(e WorkstreamTaskEvent) bool {
		return e.Kind == TaskEventAnswered && e.AskID == review.ID && e.Option == ReviewTakeOver
	})
	if answered < 0 || !threadHas(out.Events, "Taken over by Ann") || threadHas(out.Events, "Ann took it back from Afi. What it made stays") {
		t.Fatalf("the thread does not say the review was answered Take it over: %+v", out.Events)
	}

	person := TaskAsk{ID: "ask_p", Title: "Which tone?", Decider: &PersonRef{ID: "lena", Name: "Lena"}, By: &byAnn, Then: TaskRunning,
		Options: []TaskAskOption{{ID: "a", Label: "A"}}}
	task.Asks = []TaskAsk{person}
	held, err := ApplyPatch(task, TaskPatch{TakeBack: true}, ann, byAnn, []WorkstreamTask{task}, taskIDs(), taskNow)
	if err != nil || held.Task.State != TaskNeeds || len(held.Task.Asks) != 1 {
		t.Fatalf("taken back with Lena's question open: %v, %s, %+v", err, held.Task.State, held.Task.Asks)
	}
	lena := TaskActor{Handle: "lena", Edit: true, Answer: true}
	last, err := AnswerTask(held.Task, "ask_p", "a", "", lena, TaskEventBy{Kind: TaskByPerson, ID: "lena", Name: "Lena"}, Standin{}, taskIDs(), taskNow)
	if err != nil || last.Task.State != TaskUpNext {
		t.Fatalf("after Lena's answer: %v, %s", err, last.Task.State)
	}
}
