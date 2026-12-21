package factory

import (
	"slices"
	"strings"
	"time"
)

// AFI'S FINISHED WORK WAITS FOR ITS OWNER (usability walkthrough 2026-12-19,
// #47, #59; design note Fix 2). A run used to set its own task done: nobody
// accepted the comparison, and the write-up reached Done on a one-line stub
// while what waited on it became Ready. Now, where the project reviews Afi's
// work, the run's "done" becomes this Ask to the task's owner, beside what it
// made and its hand-off note. Only Accept makes the task done and lets what
// waits on it start.
//
//   - Accept: done, accepted by whoever answered.
//   - Send back: the owner's words go back to Afi, and the task runs again.
//   - Take it over: the owner does the rest; it becomes their checkbox.
//
// Whether a project reviews is its rule (WorkstreamRules.AcceptsAgentWork):
// by default only a project with more than one person does, so someone
// working alone keeps today's speed. An automation's runs are never reviewed
// (ReviewsAgentWork).

// ReviewAskID prefixes the Ask a task waits on while its owner reviews it.
const ReviewAskID = "ask_review_"

// The answers a review offers.
const (
	ReviewAccept   = "accept"
	ReviewSendBack = "send_back"
	ReviewTakeOver = "take_over"
)

// The settings of WorkstreamRules.AcceptsAgentWork.
const (
	// AcceptsAgentWorkDefault: the owner reviews in a project of more than
	// one person, and Afi's done stands for someone working alone.
	AcceptsAgentWorkDefault = "default"
	// AcceptsAgentWorkOwner: the owner reviews every finished Afi task but
	// an automation's runs.
	AcceptsAgentWorkOwner = "owner"
	// AcceptsAgentWorkAgent: Afi's done stands, as it always had.
	AcceptsAgentWorkAgent = "agent"
)

// ReviewFilesMost is how many of a task's results its review names.
const ReviewFilesMost = TaskAskFilesMost

// IsReviewAsk is whether ask asks a task's owner to accept finished work.
func IsReviewAsk(ask TaskAsk) bool { return strings.HasPrefix(ask.ID, ReviewAskID) }

// ErrInReview refuses a done on work that waits for its owner's Accept.
const ErrInReview = "this work waits for its owner's review: Accept, Send back or Take it over answers it"

// ErrInReviewState refuses any other change of state while the review waits:
// the review would stay open on a task no answer reaches.
const ErrInReviewState = "this work waits for its owner's review, so it cannot be stopped or restarted now: Accept, Send back or Take it over answers it"

// ErrAskOrDone refuses a question sent together with done: done closes every
// question on the task.
const ErrAskOrDone = "ask or say done, not both: send the question on its own, and say done once it is answered"

// ErrInReviewDoer refuses a change of who does work that waits for the task
// owner's Accept.
const ErrInReviewDoer = "this work waits for its owner's review: Accept, Send back or Take it over first, then change who does it"

// ErrReviewedDone refuses a done on Afi's work, from anyone but the task's
// owner, where the project reviews Afi's work: only the owner's Accept, or
// their own done, makes it done.
const ErrReviewedDone = "Afi's work on this task goes to its owner for review, so only they mark it done"

// ErrReviewHand refuses handing a review to someone else by anyone but the
// task's owner.
const ErrReviewHand = "this work waits for its owner's review: only they hand it to someone else"

// ErrReviewWords refuses an answer in words alone to a review.
const ErrReviewWords = "a review is answered Accept, Send back with what to change, or Take it over"

// InReview is whether t's finished work waits for its owner's Accept.
func InReview(t WorkstreamTask) bool { return slices.ContainsFunc(OpenAsks(t), IsReviewAsk) }

// ReviewsAgentWork is whether Afi's done on t waits for its owner's Accept,
// under rules r, in a project of `people` people. Only Afi's own tasks with a
// person as owner are reviewed: a Factory task's state is its job's, and an
// agent cannot accept its own work for itself. A run of an automation (a task
// that came from an order) is not reviewed either: the person who set the
// automation up already said what each run does, and a review per run would
// leave every scheduled run waiting on an Accept.
func ReviewsAgentWork(t WorkstreamTask, r WorkstreamRules, people int) bool {
	if t.DoneBy.Kind != TaskByAfi || t.Owner.Kind != TaskOwnerPerson || strings.TrimSpace(t.Owner.ID) == "" {
		return false
	}
	if _, job := IsJobTask(t.ID); job {
		return false
	}
	if t.CameFrom.Kind == TaskByOrder {
		return false
	}
	switch r.AcceptsAgentWork {
	case AcceptsAgentWorkOwner:
		return true
	case AcceptsAgentWorkAgent:
		return false
	}
	return people > 1
}

// ReviewAsk is the Ask t waits on once its doer says it is done: what it
// handed on, the brief's acceptance lines to check it against, any of its
// suggested edits nobody has kept yet (waiting), and its result files.
func ReviewAsk(t WorkstreamTask, handoff string, files, waiting []string, id string) TaskAsk {
	doer := DoerWords(t.DoneBy)
	var parts []string
	if h := strings.TrimSpace(handoff); h != "" {
		parts = append(parts, h)
	}
	if t.Brief != nil && len(t.Brief.Acceptance) > 0 {
		parts = append(parts, "Check it against the brief: "+strings.Join(t.Brief.Acceptance, "; ")+".")
	}
	if len(waiting) > 0 {
		parts = append(parts, "Its suggested edits on "+strings.Join(waiting, ", ")+" are not kept yet.")
	}
	if len(files) > ReviewFilesMost {
		files = files[:ReviewFilesMost]
	}
	return TaskAsk{
		ID:     ReviewAskID + id,
		Title:  doer + " finished. Accept the work?",
		Detail: cutWords(strings.Join(parts, "\n\n"), 1000),
		Options: []TaskAskOption{
			{ID: ReviewAccept, Label: "Accept", Recommended: true},
			{ID: ReviewSendBack, Label: "Send back", Words: true},
			{ID: ReviewTakeOver, Label: "Take it over"},
		},
		Files: files,
	}
}

// answerReview applies a review's answer once nothing else is asked. Send
// back leaves the task running, so the answer's words reach Afi as the next
// run's instructions.
//
// An Accept while another question is still open on the task is kept on
// those questions: the last of them answered makes the task done. Take it
// over is the owner's at once, so Afi never resumes on it, and the task waits
// in Up next once the other questions are answered. (Send back while another
// is open is refused before this: AnswerTask.)
func answerReview(t WorkstreamTask, option string, who PersonRef, now time.Time) WorkstreamTask {
	open := t.Ask != nil || len(t.Asks) > 0
	switch option {
	case ReviewAccept:
		if open {
			// Kept on every question still open, the task's own included: a
			// review handed on (one of Asks) leaves the owner's question in
			// the task's own Ask, and its answer may be the last.
			if t.Ask != nil {
				ask := *t.Ask
				ask.Then = TaskDone
				t.Ask = &ask
			}
			t.Asks = slices.Clone(t.Asks)
			for i := range t.Asks {
				t.Asks[i].Then = TaskDone
			}
			return t
		}
		t.State, t.DoneAt, t.Undoable = TaskDone, now.UTC().Format(time.RFC3339Nano), nil
	case ReviewTakeOver:
		doer := who
		if t.Owner.Kind == TaskOwnerPerson && t.Owner.ID != "" {
			doer = PersonRef{ID: t.Owner.ID, Name: firstNonEmpty(t.Owner.Name, t.Owner.ID)}
		}
		t.DoneBy = TaskDoneBy{Kind: TaskByPerson, ID: doer.ID, Name: doer.Name}
		if open {
			if t.Ask != nil {
				ask := *t.Ask
				ask.Then = TaskUpNext
				t.Ask = &ask
			}
			t.Asks = slices.Clone(t.Asks)
			for i := range t.Asks {
				t.Asks[i].Then = TaskUpNext
			}
			return t
		}
		t.State = TaskUpNext
	}
	return t
}

// reviewLine is the thread's line for a review's answer, "" for any other
// Ask: who accepted the work, sent it back and why, or took it over.
func reviewLine(ask TaskAsk, option, words string, who PersonRef) string {
	if !IsReviewAsk(ask) {
		return ""
	}
	name := firstNonEmpty(who.Name, who.ID)
	switch option {
	case ReviewAccept:
		return "Accepted by " + name
	case ReviewSendBack:
		line := "Sent back by " + name
		if w := strings.TrimSpace(words); w != "" {
			line += ": " + cutWords(w, 300)
		}
		return line
	case ReviewTakeOver:
		return "Taken over by " + name
	}
	return ""
}
