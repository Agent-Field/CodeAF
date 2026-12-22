package factory

import "testing"

// FROM ANOTHER SERVER, NOBODY BUT AFI DOES AFI'S WORK (review round 6 of PR
// 3170): with no record of the task, Cat could move Ann's Afi task in done by
// Bob, or by an agent, whose done needs no Accept. Now, where the work would
// be reviewed, a moved task from anyone but its owner keeps Afi or its owner
// its doer (review round 7: Ann doing her own task was refused too).
func TestAMovedTaskFromAnotherServerKeepsAfiItsDoer(t *testing.T) {
	cat := PersonRef{ID: "cat", Name: "Cat"}
	ann := TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}
	shared := ReviewPlace{People: 3, OwnerEdits: true}
	for name, doer := range map[string]TaskDoneBy{
		"Bob":      {Kind: TaskByPerson, ID: "bob", Name: "Bob"},
		"an agent": {Kind: TaskByAgent, AgentID: "ag_x", Name: "Helper"},
	} {
		doc := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskUpNext, Rev: 3, DoneBy: doer, Owner: ann}
		if _, _, err := MovedIn(doc, nil, cat, nil, shared); err == nil || err.Error() != ErrMovedDoer {
			t.Fatalf("Cat moved Ann's task in done by %s: %v", name, err)
		}
		if _, _, err := MovedIn(doc, nil, PersonRef{ID: "ann"}, nil, shared); err != nil {
			t.Fatalf("Ann's own move, done by %s: %v", name, err)
		}
	}
	doc := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskUpNext, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByPerson, ID: "Ann", Name: "Ann"}, Owner: ann}
	if _, _, err := MovedIn(doc, nil, cat, nil, shared); err != nil {
		t.Fatalf("Cat moved Ann's task in done by Ann: %v", err)
	}
}

// REVIEWED WHERE IT LEFT, REVIEWED WHERE IT ARRIVES (review round 6 of PR
// 3170): Cat released Ann's Afi task from a shared project and accepted it
// into one only she was in, where nobody reviews. Now the record's project
// decides, as a move between projects does (CheckMoveTo); and who sent it
// back, stopped it or overturned what Afi assumed, and its thread, are the
// record's.
func TestAMovedTaskIsReviewedWhereItWasReviewed(t *testing.T) {
	cat := PersonRef{ID: "cat", Name: "Cat"}
	ann := PersonRef{ID: "ann", Name: "Ann"}
	kept := WorkstreamTask{ID: "tk_a", Title: "Compare", State: TaskUpNext, Rev: 3, DoneBy: TaskDoneBy{Kind: TaskByAfi},
		Owner: TaskOwner{Kind: TaskOwnerPerson, ID: "ann", Name: "Ann"}, Assumed: []TaskAssumed{{ID: "as_1", Text: "Notion"}}}
	thread := []WorkstreamTaskEvent{{ID: "te_1", Task: "tk_a", Kind: TaskEventComment, Text: "Use March."}}
	record := &MovedRecord{Task: kept, Events: thread, From: ReviewPlace{People: 3, OwnerEdits: true}}
	for name, to := range map[string]ReviewPlace{"where nobody reviews": {People: 1, OwnerEdits: true}, "where Ann cannot edit": {People: 3}} {
		if _, _, err := MovedIn(kept, nil, cat, record, to); err == nil || err.Error() != ErrMovedOutOfReview {
			t.Fatalf("Cat moved Ann's Afi work %s: %v", name, err)
		}
	}
	doc := kept
	doc.StoppedBy, doc.SentBack = &ann, &TaskSentBack{By: ann, Why: "Again."}
	doc.Assumed = []TaskAssumed{{ID: "as_1", Text: "Notion", OverturnedBy: &ann}}
	got, events, err := MovedIn(doc, []WorkstreamTaskEvent{{ID: "te_x", Task: "tk_a", Kind: TaskEventAnswered, By: TaskEventBy{Kind: TaskByPerson, ID: "ann"}, Text: "Ship it."}}, cat, record, ReviewPlace{People: 3, OwnerEdits: true})
	if err != nil || got.StoppedBy != nil || got.SentBack != nil || got.Assumed[0].OverturnedBy != nil || len(events) != 2 || events[0].ID != "te_1" ||
		events[1].Kind != TaskEventComment || events[1].By.ID != "cat" || events[1].Text != "Ship it." {
		t.Fatalf("Cat's document's word was kept: %v, stopped %v, sent back %v, assumed %+v, thread %+v", err, got.StoppedBy, got.SentBack, got.Assumed, events)
	}
	if _, _, err := MovedIn(kept, nil, ann, record, ReviewPlace{People: 1, OwnerEdits: true}); err != nil {
		t.Fatalf("Ann's own move where nobody reviews: %v", err)
	}
}
