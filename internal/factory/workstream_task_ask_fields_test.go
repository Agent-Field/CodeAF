package factory

import (
	"strings"
	"testing"
)

// A PERSON'S ASK CANNOT MARK SOMEONE ELSE'S TASK DONE (review of PR 3170): an
// Ask a client sent kept its own then and by, so anyone who edits could raise
// one whose answer, by whoever it named, made another person's task done and
// released what waits on it, and could say someone else had raised it. The
// server now says both, and a person's Ask never takes the id of one of the
// server's own questions, whose answers accept or stop work.
func TestAPersonsAskCannotMarkSomeoneElsesTaskDone(t *testing.T) {
	ann := TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}
	bob := TaskActor{Handle: "bob", Edit: true, Answer: true}
	bobBy := TaskEventBy{Kind: TaskByPerson, ID: "bob", Name: "Bob"}
	forged := TaskEventBy{Kind: TaskByAfi, Name: "Afi"}
	waiting := func() WorkstreamTask {
		return WorkstreamTask{ID: "tk_a", Title: "Launch", State: TaskNeeds, Owner: ann,
			DoneBy: TaskDoneBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}, CreatedBy: PersonRef{ID: "ann", Name: "Ann"},
			Ask: &TaskAsk{ID: "ask_date", Title: "Which date?", By: &forged, Options: []TaskAskOption{{ID: "mon", Label: "Monday"}}}}
	}

	// Bob asks Cat, saying the answer makes Ann's task done and that Afi asked.
	added, err := ApplyPatch(waiting(), TaskPatch{AddAsk: &TaskAsk{Title: "Is the copy fine?", Decider: &PersonRef{ID: "cat", Name: "Cat"},
		Then: TaskDone, By: &forged}}, bob, bobBy, nil, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	asked := added.Task.Asks[len(added.Task.Asks)-1]
	if asked.Then != "" || asked.By == nil || asked.By.Kind != TaskByPerson || asked.By.ID != "bob" {
		t.Errorf("Bob's Ask keeps then %q and by %+v", asked.Then, asked.By)
	}
	task := added.Task
	owner := TaskActor{Handle: "ann", Edit: true, Answer: true}
	first, err := AnswerTask(task, "", "mon", "", owner, TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	last, err := AnswerTask(first.Task, asked.ID, "yes", "", TaskActor{Handle: "cat", Edit: true, Answer: true},
		TaskEventBy{Kind: TaskByPerson, ID: "cat", Name: "Cat"}, Standin{}, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if last.Task.State == TaskDone || last.Task.DoneAt != "" {
		t.Errorf("Cat's answer to Bob's Ask made Ann's task %s (done at %q)", last.Task.State, last.Task.DoneAt)
	}

	// The same in the owner's own Ask: a new one keeps no then or by of its
	// sender's.
	own, err := ApplyPatch(WorkstreamTask{ID: "tk_b", Title: "Launch", State: TaskUpNext, Owner: ann, DoneBy: TaskDoneBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}},
		TaskPatch{Ask: &TaskAsk{Title: "Ready?", Then: TaskDone, By: &forged, Options: []TaskAskOption{{ID: "yes", Label: "Yes"}}}}, bob, bobBy, nil, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if own.Task.Ask.Then != "" || own.Task.Ask.By == nil || own.Task.Ask.By.ID != "bob" {
		t.Errorf("the owner's new Ask keeps then %q and by %+v", own.Task.Ask.Then, own.Task.Ask.By)
	}

	// Neither a person nor their bot may take the id of a question only the
	// server raises: a review's Accept marks the work done.
	bot := TaskEventBy{Kind: TaskByAgent, ID: "bot:launch", Name: "Launch helper"}
	for _, id := range []string{ReviewAskID + "1", CantDoAskID + "1", TeamReviewAskID + "1", InviteChaseAskID + "1", FileChangedAskID + "1", LimitAskID + "spend_1", ConflictAskID + "1"} {
		for _, sender := range []TaskEventBy{bobBy, bot} {
			_, err := ApplyPatch(waiting(), TaskPatch{AddAsk: &TaskAsk{ID: id, Title: "Accept the work?", Decider: &PersonRef{ID: "cat", Name: "Cat"},
				Options: []TaskAskOption{{ID: ReviewAccept, Label: "Accept"}}}}, bob, sender, nil, taskIDs(), taskNow)
			if err == nil || !strings.Contains(err.Error(), "without an id") {
				t.Errorf("%s's Ask took the server's id %s: %v", sender.Name, id, err)
			}
			up := WorkstreamTask{ID: "tk_c", Title: "Launch", State: TaskUpNext, Owner: ann, DoneBy: TaskDoneBy{Kind: TaskByAfi}}
			if _, err := ApplyPatch(up, TaskPatch{Ask: &TaskAsk{ID: id, Title: "Accept the work?", Options: []TaskAskOption{{ID: ReviewAccept, Label: "Accept"}}}},
				bob, sender, nil, taskIDs(), taskNow); err == nil {
				t.Errorf("%s's own-slot Ask took the server's id %s", sender.Name, id)
			}
		}
	}
	// The server's own agent still raises its review through the same door.
	running := WorkstreamTask{ID: "tk_d", Title: "Compare", State: TaskRunning, Owner: ann, DoneBy: TaskDoneBy{Kind: TaskByAfi}}
	review := ReviewAsk(running, "Notion wins.", nil, nil, "2")
	raised, err := ApplyPatch(running, TaskPatch{Ask: &review}, TaskActor{Edit: true}, TaskEventBy{Kind: TaskByAfi, Name: "Afi"}, nil, taskIDs(), taskNow)
	if err != nil || !InReview(raised.Task) || raised.Task.Ask.By == nil || raised.Task.Ask.By.Kind != TaskByAfi {
		t.Fatalf("Afi's review: %v %+v", err, raised.Task.Ask)
	}

	// The same Ask sent again, put off till later, keeps what the server
	// gave it: an Accept kept on it still makes the task done when answered.
	kept := waiting()
	kept.Ask.Then = TaskDone
	later, err := ApplyPatch(kept, TaskPatch{Ask: &TaskAsk{ID: "ask_date", Title: "Which date?", LaterUntil: "2026-11-17T09:00:00Z", Then: TaskUpNext,
		By: &bobBy, Options: []TaskAskOption{{ID: "mon", Label: "Monday"}}}}, owner, TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}, nil, taskIDs(), taskNow)
	if err != nil {
		t.Fatal(err)
	}
	if later.Task.Ask.LaterUntil == "" || later.Task.Ask.Then != TaskDone || later.Task.Ask.By == nil || later.Task.Ask.By.Kind != TaskByAfi {
		t.Fatalf("the Ask put off keeps %+v", later.Task.Ask)
	}
}

// A TASK IN REVIEW KEEPS WAITING ON IT (review of PR 3170): Stop, and any
// change of state but Won't do, left the review open on a task that no longer
// waited, where no answer could reach it. Won't do closes the task, its review
// with it.
func TestATaskInReviewIsNotStoppedOrRestartedPastItsReview(t *testing.T) {
	review := func() WorkstreamTask {
		task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, DoneBy: TaskDoneBy{Kind: TaskByAfi},
			Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
		ask := ReviewAsk(task, "Notion wins.", nil, nil, "1")
		task.Ask = &ask
		return task
	}
	for _, who := range []TaskEventBy{{Kind: TaskByPerson, ID: "ann", Name: "Ann"}, {Kind: TaskByPerson, ID: "bob", Name: "Bob"}, {Kind: TaskByAfi, Name: "Afi"}} {
		actor := TaskActor{Handle: who.ID, Edit: true, Answer: true, Govern: true}
		for _, state := range []string{TaskStopped, TaskRunning, TaskUpNext, TaskFailed, TaskInterrupted, TaskNoReport} {
			out, err := ApplyPatch(review(), TaskPatch{State: &state}, actor, who, nil, taskIDs(), taskNow)
			if err == nil || err.Error() != ErrInReviewState {
				t.Errorf("%s set a task in review %s: %v (now %s)", firstNonEmpty(who.Name, who.Kind), state, err, out.Task.State)
			}
		}
	}
	wont := TaskWontDo
	out, err := ApplyPatch(review(), TaskPatch{State: &wont}, TaskActor{Handle: "ann", Edit: true, Answer: true}, TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}, nil, taskIDs(), taskNow)
	if err != nil || out.Task.State != TaskWontDo || out.Task.Ask != nil || InReview(out.Task) {
		t.Fatalf("won't do on a task in review: %v, %s, review %+v", err, out.Task.State, out.Task.Ask)
	}
}
