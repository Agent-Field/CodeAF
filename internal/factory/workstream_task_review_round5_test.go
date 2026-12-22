package factory

import (
	"testing"
	"time"
)

// A REVIEW'S ANSWER STANDS (review round 5 of PR 3170): a moved-in document
// carried an answered review in Undoable, and Cat's undo of it opened Ann's
// review for Cat to accept. A review's answer is never undone, and never
// kept to be undone.
func TestAReviewsAnswerIsNeverUndone(t *testing.T) {
	cat := TaskActor{Handle: "cat", Edit: true, Answer: true, Govern: true}
	byCat := TaskEventBy{Kind: TaskByPerson, ID: "cat", Name: "Cat"}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	q := TaskAsk{ID: "ask_q", Title: "Which?", Options: []TaskAskOption{{ID: "a", Label: "A"}}, AskedAt: taskNow.Format(time.RFC3339Nano)}
	task.Ask = &q
	r := ReviewAsk(task, "done", nil, nil, "9")
	task.Undoable = []TaskAnswered{{Ask: r, Option: ReviewAccept, Answer: "Accept", By: PersonRef{ID: "cat", Name: "Cat"}, At: taskNow.Format(time.RFC3339Nano)}}
	_, err := ApplyPatch(task, TaskPatch{UndoAnswer: r.ID}, cat, byCat, []WorkstreamTask{task}, taskIDs(), taskNow)
	if err == nil || err.Error() != ErrReviewUndo {
		t.Fatalf("Cat's undo of a review's answer: %v", err)
	}

	// Take it over leaves the task not done: its answer is not kept to undo.
	ann := TaskActor{Handle: "ann", Edit: true, Answer: true}
	byAnn := TaskEventBy{Kind: TaskByPerson, ID: "ann", Name: "Ann"}
	open := WorkstreamTask{ID: "tk_b", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	review := ReviewAsk(open, "done", nil, nil, "1")
	review.Reversible = true
	open.Ask = &review
	ch, err := AnswerTask(open, review.ID, ReviewTakeOver, "", ann, byAnn, Standin{}, taskIDs(), taskNow)
	if err != nil || len(ch.Task.Undoable) != 0 {
		t.Fatalf("Take it over: %v, undoable %+v", err, ch.Task.Undoable)
	}
}

// A MOVE IS NOT A REWRITE OF WHY THE TASK IS REVIEWED (review round 5 of PR
// 3170): from anyone but its owner, a moved task arrives as this server last
// kept it, or, from another server, with nothing of the document's that
// would spare Afi's work its owner's review.
func TestAMovedTaskArrivesAsItLeft(t *testing.T) {
	cat := PersonRef{ID: "cat", Name: "Cat"}
	ann := TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}
	record := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskUpNext, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi}, Owner: ann,
		CameFrom: TaskCameFrom{Kind: TaskByPerson, ID: "bob"}, CreatedBy: PersonRef{ID: "bob", Name: "Bob"}}
	doc := record
	doc.CameFrom = TaskCameFrom{Kind: TaskByOrder, OrderID: "a1b2", Run: 1}
	doc.CreatedBy = PersonRef{ID: "ann"}
	doc.AnsweredBy = &PersonRef{ID: "cat"}
	doc.Undoable = []TaskAnswered{{Ask: TaskAsk{ID: ReviewAskID + "9"}, Option: ReviewAccept, By: cat}}

	got, err := moveIn(doc, cat, &record, 3)
	if err != nil || got.CameFrom != record.CameFrom || got.CreatedBy != record.CreatedBy || got.Undoable != nil || got.AnsweredBy != nil {
		t.Fatalf("from this server: %v, came from %+v, made by %+v, undoable %+v, answered by %v", err, got.CameFrom, got.CreatedBy, got.Undoable, got.AnsweredBy)
	}
	if !ReviewsAgentWork(got, WorkstreamRules{}, 3) {
		t.Fatal("Afi's work arrived unreviewed")
	}
	got, err = moveIn(doc, cat, nil, 3)
	if err != nil || got.CameFrom.Kind == TaskByOrder || got.CreatedBy != cat || got.Undoable != nil || got.AnsweredBy != nil {
		t.Fatalf("from another server: %v, came from %+v, made by %+v, undoable %+v", err, got.CameFrom, got.CreatedBy, got.Undoable)
	}

	cats := doc
	cats.DoneBy = TaskDoneBy{Kind: TaskByPerson, ID: "cat", Name: "Cat"}
	for name, rec := range map[string]*WorkstreamTask{"from this server": &record, "from another server": nil} {
		if _, err := moveIn(cats, cat, rec, 3); err == nil || err.Error() != ErrMovedDoer {
			t.Fatalf("%s, Cat made herself the doer: %v", name, err)
		}
	}
	if _, err := moveIn(cats, cat, nil, 1); err != nil {
		t.Fatalf("from another server, where nobody reviews: %v", err)
	}
	done := doc
	done.State = TaskDone
	if _, err := moveIn(done, cat, &record, 3); err == nil || err.Error() != ErrMovedReviewedDone {
		t.Fatalf("Cat moved in Ann's Afi work done: %v", err)
	}

	// Ann's own move keeps her document.
	got, err = moveIn(cats, PersonRef{ID: "ann"}, &record, 3)
	if err != nil || got.DoneBy.ID != "cat" || got.CameFrom.Kind != TaskByOrder {
		t.Fatalf("Ann's own move: %v, %+v", err, got)
	}
}

// moveIn is MovedIn of doc by mover, under the default rules, into a project
// of `people` people its owner edits, record kept in one alike.
func moveIn(doc WorkstreamTask, mover PersonRef, record *WorkstreamTask, people int) (WorkstreamTask, error) {
	var kept *MovedRecord
	if record != nil {
		kept = &MovedRecord{Task: *record, From: ReviewPlace{People: people, OwnerEdits: true}}
	}
	got, _, err := MovedIn(doc, nil, mover, kept, ReviewPlace{People: people, OwnerEdits: true})
	return got, err
}

// NOR DOES A MOVE BETWEEN PROJECTS LAUNDER THE REVIEW (review round 5 of PR
// 3170).
func TestAMoveBetweenProjectsKeepsTheReview(t *testing.T) {
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskUpNext, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	shared := ReviewPlace{People: 3, OwnerEdits: true}
	alone := ReviewPlace{People: 1, OwnerEdits: true}
	closed := ReviewPlace{People: 3}
	for name, to := range map[string]ReviewPlace{"where nobody reviews": alone, "where Ann cannot edit": closed} {
		if err := CheckMoveTo(task, "cat", shared, to); err == nil || err.Error() != ErrMovedOutOfReview {
			t.Fatalf("Cat moved Ann's Afi work %s: %v", name, err)
		}
	}
	if err := CheckMoveTo(task, "cat", shared, shared); err != nil {
		t.Fatalf("Cat moved it where Ann reviews it: %v", err)
	}
	done := task
	done.State = TaskDone
	if err := CheckMoveTo(done, "cat", alone, shared); err == nil || err.Error() != ErrMovedReviewedDone {
		t.Fatalf("Cat moved Afi's work in done: %v", err)
	}
	if err := CheckMoveTo(done, "ann", shared, alone); err != nil {
		t.Fatalf("Ann's own move: %v", err)
	}
	review := ReviewAsk(task, "done", nil, nil, "1")
	in := task
	in.State, in.Ask = TaskNeeds, &review
	if err := CheckMoveTo(in, "ann", shared, shared); err == nil || err.Error() != ErrInReview {
		t.Fatalf("Ann moved her task in review: %v", err)
	}
}

// A REVIEW IS NOT PASSED ON FOR ACCEPTANCE (review round 5 of PR 3170):
// Ann's open review went, with her task, to Cat, who had removed her. Now it
// ends as Take it over: Cat does the work herself, in Up next; another
// question still open keeps the task waiting, and its answer leaves it in Up
// next. Nobody to take it leaves Afi its doer, in Up next.
func TestAReviewWhoseOwnerLeftEndsAsTakeItOver(t *testing.T) {
	by := TaskEventBy{Kind: TaskByPerson, ID: "cat", Name: "Cat"}
	task := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskNeeds, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}}
	review := ReviewAsk(task, "done", nil, nil, "1")
	task.Ask = &review
	gone := map[string]bool{"ann": true}

	next, events, changed := HandOn(task, gone, "cat", "Cat", by, taskIDs(), taskNow)
	if !changed || InReview(next) || next.State != TaskUpNext || next.Owner.ID != "cat" || next.DoneBy != (TaskDoneBy{Kind: TaskByPerson, ID: "cat", Name: "Cat"}) {
		t.Fatalf("handed on: %v, %s, owner %+v, doer %+v, ask %v", changed, next.State, next.Owner, next.DoneBy, next.Ask)
	}
	if len(events) != 2 || events[1].Text != "Ann can no longer review Afi's work, so it is taken over by Cat" {
		t.Fatalf("thread: %+v", events)
	}

	other := task
	other.Asks = []TaskAsk{{ID: "ask_p", Title: "Ok?", Decider: &PersonRef{ID: "bob"}}}
	next, _, _ = HandOn(other, gone, "cat", "Cat", by, taskIDs(), taskNow)
	if InReview(next) || next.State != TaskNeeds || len(next.Asks) != 1 || next.Asks[0].Then != TaskUpNext {
		t.Fatalf("with another question open: %s, asks %+v", next.State, next.Asks)
	}

	next, _, _ = HandOn(task, gone, "", "", by, taskIDs(), taskNow)
	if InReview(next) || next.State != TaskUpNext || next.Owner.Kind != TaskOwnerEveryone || next.DoneBy.Kind != TaskByAfi {
		t.Fatalf("nobody to take it: %s, owner %+v, doer %+v", next.State, next.Owner, next.DoneBy)
	}
}
