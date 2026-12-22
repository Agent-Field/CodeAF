package factory

import (
	"testing"
	"time"
)

// A REVIEW IS ITS OWNER'S, AND SO IS THE TASK WHILE IT WAITS (review round 4
// of PR 3170): Cat, who looks after the project, could not hand Ann's review
// to herself, so she made herself the task's owner, and the review, which
// goes to whoever owns the task, was hers to accept. Or she made the task
// Everyone's, and Bob, who only edits, accepted it. Both are refused; Ann
// still hands her task on, to one person, who then reviews it.
func TestOnlyTheOwnerHandsOnATaskInReview(t *testing.T) {
	cat := TaskActor{Handle: "cat", Edit: true, Answer: true, Govern: true}
	byCat := TaskEventBy{Kind: TaskByPerson, ID: "cat", Name: "Cat"}
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	review := ReviewAsk(task, "Notion wins.", nil, nil, "1")
	task.Ask = &review
	all := []WorkstreamTask{task}
	for _, to := range []TaskOwner{{Kind: TaskOwnerPerson, ID: "cat", Name: "Cat"}, {Kind: TaskOwnerEveryone}} {
		_, err := ApplyPatch(task, TaskPatch{Owner: &to}, cat, byCat, all, taskIDs(), taskNow)
		if err == nil || err.Error() != ErrReviewOwner {
			t.Fatalf("Cat handed Ann's task in review to %+v: %v", to, err)
		}
	}
	if _, err := ApplyPatch(task, TaskPatch{Owner: &TaskOwner{Kind: TaskOwnerEveryone}}, ann, byAnn, all, taskIDs(), taskNow); err == nil || err.Error() != ErrReviewEveryone {
		t.Fatalf("Ann made her task in review Everyone's: %v", err)
	}
	moved, err := ApplyPatch(task, TaskPatch{Owner: &TaskOwner{Kind: TaskOwnerPerson, ID: "bob", Name: "Bob"}}, ann, byAnn, all, taskIDs(), taskNow)
	if err != nil || moved.Task.Owner.ID != "bob" || !InReview(moved.Task) {
		t.Fatalf("Ann handed her task on: %v, %+v", err, moved.Task.Owner)
	}
	// Outside a review, whoever looks after the project still hands it on.
	free := task
	free.Ask, free.State = nil, TaskUpNext
	if _, err := ApplyPatch(free, TaskPatch{Owner: &TaskOwner{Kind: TaskOwnerPerson, ID: "cat", Name: "Cat"}}, cat, byCat, []WorkstreamTask{free}, taskIDs(), taskNow); err != nil {
		t.Fatalf("Cat handed on a task not in review: %v", err)
	}
}

// NOR DOES ANYONE BUT ITS OWNER TAKE AFI'S WORK OFF IT BEFORE ITS REVIEW
// (review round 4 of PR 3170): Cat made herself the doer of Ann's Afi task,
// then ticked it, and Ann never accepted Afi's work. Where the project
// reviews Afi's work, only Ann changes its doer; Cat still says Won't do, and
// where the project does not review, Cat still changes who does it.
func TestOnlyTheOwnerTakesReviewedAfiWorkOffAfi(t *testing.T) {
	cat := TaskActor{Handle: "cat", Edit: true, Answer: true, Govern: true}
	byCat := TaskEventBy{Kind: TaskByPerson, ID: "cat", Name: "Cat"}
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	toCat := TaskDoneBy{Kind: TaskByPerson, ID: "cat", Name: "Cat"}
	for _, state := range []string{TaskUpNext, TaskNeeds, TaskStopped, TaskFailed, TaskWontDo} {
		task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: state, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
			Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
		if state == TaskNeeds {
			ask := CantDoAsk("Afi", "needs the API key", "1")
			task.Ask = &ask
		}
		all := []WorkstreamTask{task}
		_, err := ApplyPatch(task, TaskPatch{DoneBy: &toCat, Reviewed: true}, cat, byCat, all, taskIDs(), taskNow)
		if err == nil || err.Error() != ErrReviewedDoer {
			t.Fatalf("%s: Cat made herself the doer of Ann's Afi work: %v", state, err)
		}
		if _, err := ApplyPatch(task, TaskPatch{DoneBy: &toCat}, cat, byCat, all, taskIDs(), taskNow); err != nil {
			t.Fatalf("%s: where the project does not review, Cat changes the doer: %v", state, err)
		}
		if _, err := ApplyPatch(task, TaskPatch{DoneBy: &toCat, Reviewed: true}, ann, byAnn, all, taskIDs(), taskNow); err != nil {
			t.Fatalf("%s: Ann hands her own task to Cat: %v", state, err)
		}
	}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskUpNext, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	wont := TaskWontDo
	if _, err := ApplyPatch(task, TaskPatch{State: &wont}, cat, byCat, []WorkstreamTask{task}, taskIDs(), taskNow); err != nil {
		t.Fatalf("Cat says Won't do: %v", err)
	}
}

// THE SERVER'S QUESTION IS ANSWERED, NOT CLEARED OR REPLACED (review round 4
// of PR 3170): Bob, who edits, cleared Afi's can't-do question on Ann's task
// ("ask": null), which left it waiting on nothing, or put a look-alike with a
// new id in its place, whose answer set the task running. Both are refused
// to him; Ann may still take the question away, and the server's own agent
// door still raises a fresh one.
func TestTheServersQuestionIsNotClearedOrReplacedByAnEditor(t *testing.T) {
	bob := TaskActor{Handle: "bob", Edit: true, Answer: true}
	byBob := TaskEventBy{Kind: TaskByPerson, ID: "bob", Name: "Bob"}
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	afi := TaskEventBy{Kind: TaskByAfi, Name: "Afi"}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	cd := CantDoAsk("Afi", "needs the API key", "1")
	cd.By, cd.AskedAt = &afi, taskNow.Format(time.RFC3339)
	task.Ask = &cd
	all := []WorkstreamTask{task}
	mine := TaskAsk{Title: "Can you give Afi what it needs?", Options: []TaskAskOption{{ID: "x", Label: "Drop it"}}}
	for name, p := range map[string]TaskPatch{"clear": {ClearAsk: true}, "replace": {Ask: &mine}} {
		if _, err := ApplyPatch(task, p, bob, byBob, all, taskIDs(), taskNow); err == nil || err.Error() != ErrServerAskKept {
			t.Fatalf("Bob's %s of Afi's question: %v", name, err)
		}
	}
	if cl, err := ApplyPatch(task, TaskPatch{ClearAsk: true}, ann, byAnn, all, taskIDs(), taskNow); err != nil || cl.Task.Ask != nil {
		t.Fatalf("Ann takes Afi's question away: %v", err)
	}
	again := CantDoAsk("Afi", "still needs the key", "2")
	if out, err := ApplyPatch(task, TaskPatch{Ask: &again}, TaskActor{Handle: "", Edit: true}, afi, all, taskIDs(), taskNow); err != nil || out.Task.Ask.ID != again.ID {
		t.Fatalf("Afi's door raises a fresh question: %v", err)
	}
	// A person's own question on the task is theirs to change, as before.
	plain := task
	own := TaskAsk{ID: "ask_mine", Title: "Which tone?", By: &byBob, Options: []TaskAskOption{{ID: "a", Label: "A"}}}
	plain.Ask = &own
	if _, err := ApplyPatch(plain, TaskPatch{ClearAsk: true}, bob, byBob, []WorkstreamTask{plain}, taskIDs(), taskNow); err != nil {
		t.Fatalf("Bob clears a person's question: %v", err)
	}
}

// TAKE IT BACK WITHOUT A REVIEW LEAVES THE OWNER'S CHECKBOX (review round 4 of
// PR 3170): Ann took back Afi's task while Lena's question to her was open;
// the question kept the "then" it had while Afi ran, so Lena's answer set
// Ann's own task running with nothing behind it. It waits in Up next.
func TestTakeItBackWithAQuestionOpenWaitsInUpNext(t *testing.T) {
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	lena := TaskActor{Handle: "lena", Edit: true, Answer: true}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	task.Asks = []TaskAsk{{ID: "ask_p", Title: "Which tone?", Decider: &PersonRef{ID: "lena", Name: "Lena"}, By: &byAnn, Then: TaskRunning,
		Options: []TaskAskOption{{ID: "a", Label: "A"}}}}
	held, err := ApplyPatch(task, TaskPatch{TakeBack: true}, ann, byAnn, []WorkstreamTask{task}, taskIDs(), taskNow)
	if err != nil || held.Task.State != TaskNeeds || held.Task.DoneBy.ID != "ann" {
		t.Fatalf("taken back: %v, %s", err, held.Task.State)
	}
	last, err := AnswerTask(held.Task, "ask_p", "a", "", lena, TaskEventBy{Kind: TaskByPerson, ID: "lena", Name: "Lena"}, Standin{}, taskIDs(), taskNow)
	if err != nil || last.Task.State != TaskUpNext {
		t.Fatalf("after Lena's answer Ann's own task is %s (%v)", last.Task.State, err)
	}
}

// AN AUTOMATION'S RUN IS ONE THE AUTOMATION MADE (review round 4 of PR 3170):
// Bob made a task for Ann that said it came from an order, and Afi's work on
// it was never reviewed. Only a run of an order the server runs, or a desk
// order's run its owner made, is exempt; a client never says a task came
// from one of the server's orders.
func TestOnlyAnAutomationsOwnRunSkipsTheReview(t *testing.T) {
	ann := TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}
	afi := TaskDoneBy{Kind: TaskByAfi}
	desk := TaskCameFrom{Kind: TaskByOrder, OrderID: "a1b2", Run: 2}
	for _, c := range []struct {
		name string
		t    WorkstreamTask
		want bool
	}{
		{"the server's order", WorkstreamTask{ID: "tk_a", DoneBy: afi, Owner: ann, CreatedBy: PersonRef{ID: "bob"}, CameFrom: TaskCameFrom{Kind: TaskByOrder, OrderID: ServerOrderPrefix + "1", Run: 2}}, false},
		{"Ann's desk order", WorkstreamTask{ID: "tk_b", DoneBy: afi, Owner: ann, CreatedBy: PersonRef{ID: "ann"}, CameFrom: desk}, false},
		{"Bob's word that it came from an order", WorkstreamTask{ID: "tk_c", DoneBy: afi, Owner: ann, CreatedBy: PersonRef{ID: "bob"}, CameFrom: desk}, true},
	} {
		if got := ReviewsAgentWork(c.t, WorkstreamRules{}, 3); got != c.want {
			t.Errorf("%s: reviews = %v, want %v", c.name, got, c.want)
		}
	}
	if err := ClientCameFrom(&TaskCameFrom{Kind: TaskByOrder, OrderID: ServerOrderPrefix + "1"}); err == nil {
		t.Fatal("a client said its task came from the server's order")
	}
	if err := ClientCameFrom(&desk); err != nil {
		t.Fatalf("a desk's order run: %v", err)
	}
}

// A MOVED TASK DOES NOT MAKE AFI'S WORK DONE (review round 4 of PR 3170).
func TestAMovedTaskDoesNotMakeReviewedAfiWorkDone(t *testing.T) {
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskDone, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}, CameFrom: TaskCameFrom{Kind: TaskByOrder, OrderID: "a1b2"}, CreatedBy: PersonRef{ID: "ann"}}
	if err := CheckMovedIn(task, "cat", WorkstreamRules{}, 3); err == nil || err.Error() != ErrMovedReviewedDone {
		t.Fatalf("Cat moved in Ann's Afi work done: %v", err)
	}
	waits := task
	waits.State = TaskNeeds
	waits.Asks = []TaskAsk{{ID: "ask_p", Title: "Ok?", Then: TaskDone, Decider: &PersonRef{ID: "cat"}}}
	if err := CheckMovedIn(waits, "cat", WorkstreamRules{}, 3); err == nil {
		t.Fatal("Cat moved in Ann's Afi work done on her own answer")
	}
	for name, err := range map[string]error{
		"Ann's own":       CheckMovedIn(task, "ann", WorkstreamRules{}, 3),
		"working alone":   CheckMovedIn(task, "cat", WorkstreamRules{}, 1),
		"not done":        CheckMovedIn(WorkstreamTask{ID: "tk_b", State: TaskUpNext, DoneBy: task.DoneBy, Owner: task.Owner}, "cat", WorkstreamRules{}, 3),
		"a person's work": CheckMovedIn(WorkstreamTask{ID: "tk_c", State: TaskDone, DoneBy: TaskDoneBy{Kind: TaskByPerson, ID: "cat"}, Owner: task.Owner}, "cat", WorkstreamRules{}, 3),
	} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	back := waits
	back.Ask = &TaskAsk{ID: "ask_q", Title: "Which?", AskedAt: "2020-01-01T00:00:00Z"}
	StampMovedAsks(&back, "2026-12-21T10:00:00Z")
	if back.Ask.AskedAt != "2026-12-21T10:00:00Z" || back.Asks[0].AskedAt != "2026-12-21T10:00:00Z" || waits.Asks[0].AskedAt != "" {
		t.Fatalf("a moved task's questions are asked when they arrive: %+v %+v", back.Ask, back.Asks)
	}
}
