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

// ErrReviewOwner refuses a change of the task's owner while its review waits,
// by anyone but that owner: the review is the owner's, and whoever owns the
// task answers it.
const ErrReviewOwner = "this work waits for its owner's review: only they hand the task to someone else"

// ErrReviewEveryone refuses handing a task in review to Everyone: a review is
// one person's to answer.
const ErrReviewEveryone = "this work waits for its owner's review: hand the task to one person, who then reviews it"

// ErrReviewedDoer refuses a change of who does Afi's work, away from Afi, by
// anyone but the task's owner, where the project reviews Afi's work: the new
// doer's done would stand where Afi's waits for the owner's Accept.
const ErrReviewedDoer = "Afi's work on this task goes to its owner for review, so only they change who does it"

// ErrServerAskKept refuses clearing or replacing one of the server's own
// questions by anyone but the task's owner: the task would wait on nothing, or
// on a look-alike whose answer the server never acts on.
const ErrServerAskKept = "this question is answered, never cleared or replaced: only the task's owner may take it away"

// ReviewOwnerChange is whether the owner of t may change to `to` by the person
// handle, while t's work waits for its owner to review it (nil when it does not
// wait). A REVIEW IS ITS OWNER'S (review round 4 of PR 3170): whoever looked
// after the project made themselves the task's owner, or made it Everyone's,
// and the review, which goes to whoever owns the task, was then theirs to
// accept. Only the owner hands a task in review on, and only to one person.
func ReviewOwnerChange(t WorkstreamTask, handle string, to TaskOwner) error {
	switch {
	case !InReview(t) || (to.Kind == t.Owner.Kind && NormalizeHandle(to.ID) == NormalizeHandle(t.Owner.ID)):
		return nil
	case t.Owner.Kind != TaskOwnerPerson || handle == "" || NormalizeHandle(t.Owner.ID) != NormalizeHandle(handle):
		return TaskRefused(ErrReviewOwner)
	case to.Kind != TaskOwnerPerson:
		return TaskRefused(ErrReviewEveryone)
	}
	return nil
}

// ErrReviewUndo refuses undoing a review's answer: Accept, Send back and Take
// it over each stand once given.
const ErrReviewUndo = "a review's answer stands and is not undone"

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
//
// AN AUTOMATION'S RUN IS ONE THE AUTOMATION MADE (review round 4 of PR 3170):
// anyone who edits could create a task that said it came from an order, for
// someone else, and Afi's work on it was never reviewed. A run of an order
// the server runs is the server's own (ServerOrderTask; a client never sends
// one, see ClientCameFrom). An order a person's desk runs is the desk's, and
// the server cannot see it, so its run is exempt only when it is that
// person's own: made by the task's owner.
func ReviewsAgentWork(t WorkstreamTask, r WorkstreamRules, people int) bool {
	if t.DoneBy.Kind != TaskByAfi || t.Owner.Kind != TaskOwnerPerson || strings.TrimSpace(t.Owner.ID) == "" {
		return false
	}
	if _, job := IsJobTask(t.ID); job {
		return false
	}
	if t.CameFrom.Kind == TaskByOrder && (ServerOrderTask(t) || NormalizeHandle(t.CreatedBy.ID) == NormalizeHandle(t.Owner.ID)) {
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

// ErrMovedReviewedDone refuses a task moved into a project, from another
// place, that says Afi's work on it is done, or is done once a question is
// answered, by anyone but its owner, where the project reviews Afi's work.
const ErrMovedReviewedDone = "Afi's work on this task goes to its owner for review, so only they move it here done"

// ErrMovedServerAsk refuses moving a task out while one of the server's own
// questions waits on it: its answer acts here, and the place it moves to
// could not tell it from one a client wrote.
const ErrMovedServerAsk = "Answer the question waiting on this task before moving it"

// CheckMovedIn checks a task moved into a project from another place (a
// place transfer's payload), whose document the client sends whole, by the
// person moving it, under the project's rules r and its `people` people.
// THE MOVE DOES NOT MAKE AFI'S WORK DONE (review round 4 of PR 3170): whoever
// looked after a project released a task in review and accepted it back,
// edited to done with no review, and it stood done with nobody's Accept.
// Where the project reviews Afi's work, a moved task that is done, or that a
// question's answer makes done, comes only from its owner. Where it came
// from is not taken from the document: a run of an order is not exempt here.
func CheckMovedIn(t WorkstreamTask, mover string, r WorkstreamRules, people int) error {
	plain := t
	plain.CameFrom = TaskCameFrom{}
	if !ReviewsAgentWork(plain, r, people) || (mover != "" && NormalizeHandle(t.Owner.ID) == NormalizeHandle(mover)) {
		return nil
	}
	if arrivesDone(t) {
		return TaskRefused(ErrMovedReviewedDone)
	}
	return nil
}

// arrivesDone is whether t is done, or is done once a question on it is
// answered.
func arrivesDone(t WorkstreamTask) bool {
	return t.State == TaskDone || slices.ContainsFunc(OpenAsks(t), func(a TaskAsk) bool { return a.Then == TaskDone })
}

// ServerAskOpen is whether one of the server's own questions waits on t
// (isServerAsk): a review, a can't-do, a file, a limit, a decision's
// exception or an automation's "Run … now?".
func ServerAskOpen(t WorkstreamTask) bool {
	return slices.ContainsFunc(OpenAsks(t), func(a TaskAsk) bool { return isServerAsk(t, a.ID) })
}

// StampMovedAsks gives every question on a moved task the time it arrived
// (stamp): its document is the client's, and a question back-dated past the
// stand-in's wait would let the stand-in answer it at once (Standin.Covers).
func StampMovedAsks(t *WorkstreamTask, stamp string) {
	if t.Ask != nil {
		ask := *t.Ask
		ask.AskedAt = stamp
		t.Ask = &ask
	}
	t.Asks = slices.Clone(t.Asks)
	for i := range t.Asks {
		t.Asks[i].AskedAt = stamp
	}
}

// ErrMovedDoer refuses a moved task whose doer is not the one it left with,
// by anyone but its owner: Afi's work would arrive as someone else's, whose
// done needs nobody's Accept. Only a task a person owns is refused it, so
// "the task's owner" always names someone.
const ErrMovedDoer = "only the task's owner changes who does it on the way: move it as it is, then change who does it"

// ErrMovedStillHere refuses a task arriving in one of this server's projects
// while another of them still holds it: on one server, only a task released
// from its project arrives in another.
const ErrMovedStillHere = "This task is still in another project here. Move it from there."

// MovedRecord is this server's own record of a task arriving in one of its
// projects: the task and its thread as it last left one of them (the receipt
// of its release, or the task still kept there), and that project as
// CheckMoveTo reads it.
//
// Receipt is whether the record is a release's receipt rather than the task as
// a project keeps it now, and ReleasedBy who released it.
type MovedRecord struct {
	Task       WorkstreamTask
	Events     []WorkstreamTaskEvent
	From       ReviewPlace
	Receipt    bool
	ReleasedBy string
}

// handedOnElsewhere is whether r, a release's receipt, may be older than t,
// the task moved in by mover: t names another owner than r, and the mover is
// neither r's owner nor whoever released it, so it passed through other hands
// after it left (another server, where it was handed on). Whoever released
// it carries it back as it left; the owner is always the owner.
func (r MovedRecord) handedOnElsewhere(t WorkstreamTask, mover PersonRef) bool {
	same := func(a, b string) bool { return NormalizeHandle(a) == NormalizeHandle(b) }
	owner := r.Task.Owner
	if !r.Receipt || (t.Owner.Kind == owner.Kind && same(t.Owner.ID, owner.ID)) || same(mover.ID, r.ReleasedBy) {
		return false
	}
	return owner.Kind != TaskOwnerPerson || !same(mover.ID, owner.ID)
}

// movedThread is base, the server's own thread of a moved task, with each line
// of moved (the document's thread) whose id it lacks after it, in order. as,
// when set, is who the lines are from: each arrives as their plain comment,
// with its words, so a line written on the way is kept and none of them poses
// as a review, a decision, an answer or anyone else's word; one with no
// words carries nothing anyone wrote.
func movedThread(base, moved []WorkstreamTaskEvent, as *PersonRef) []WorkstreamTaskEvent {
	out := slices.Clone(base)
	seen := map[string]bool{}
	for _, e := range base {
		seen[e.ID] = true
	}
	for _, e := range moved {
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		if as != nil {
			text := strings.TrimSpace(e.Text)
			if text == "" {
				text = strings.TrimSpace(strings.TrimSpace(e.Question) + " " + strings.TrimSpace(e.Answer))
			}
			if text == "" {
				continue
			}
			e = WorkstreamTaskEvent{ID: e.ID, Task: e.Task, At: e.At, By: TaskEventBy{Kind: TaskByPerson, ID: as.ID, Name: as.Name},
				Kind: TaskEventComment, Text: text}
		}
		out = append(out, e)
	}
	return out
}

// MovedIn is t, a task moved into a project from another place (a place
// transfer's payload, whose document and thread (events) the client sends
// whole), as the project (to) keeps it, moved by mover. record is this
// server's own record of the task, found by its id alone (whatever revision
// the move names), nil when it comes from another server.
//
// A MOVE IS NOT A REWRITE OF WHY THE TASK IS REVIEWED (review round 5 of PR
// 3170): whoever looked after a project released the owner's Afi task and
// accepted it back saying it came from an automation the owner made, so Afi's
// done stood with no review; or saying they did it themselves, then ticked
// it; or carrying an answered review as undoable, whose undo opened it for
// them to decide. NOR AT ANOTHER REVISION (review round 6): the record was
// looked up at the revision the move named, so the same move at any other
// revision found none and arrived done. From anyone but its owner (record's,
// when there is one):
//   - where it came from, who made it, the answers kept on it, who sent it
//     back, stopped it or overturned what Afi assumed, and its thread are the
//     server's (record's), never the document's; from another server, an
//     automation's run is not taken from the document, and the mover made it;
//   - who does it is the one it left with; from another server, nobody but
//     Afi does Afi's work where it would be reviewed;
//   - Afi's work reviewed where it left is reviewed where it arrives, by an
//     owner who may edit there (CheckMoveTo);
//   - Afi's work does not arrive done (CheckMovedIn).
//
// From anyone, one of the server's own questions does not arrive: release
// refuses one, so a document carrying one wrote it (ErrMovedServerAsk).
//
// NOTHING ANYONE WROTE IS LOST ON THE WAY (review round 7 of PR 3170): the
// record's thread replaced the document's, so a steward's honest round trip,
// or anyone's of an Everyone's task, dropped every line written while it was
// away. Now the record's thread is the base and each line it lacks follows
// (movedThread): from the owner as written, from anyone else as the mover's
// own plain comment. A doer changed on the way is refused only on Afi's work
// reviewed where it left or where it arrives, on a person's task; from
// another server, only a person other than its owner, or an agent, doing
// Afi's work where it would be reviewed. A receipt the task may have
// outgrown, handed on elsewhere (handedOnElsewhere), is judged as from
// another server, keeping the receipt's thread too.
func MovedIn(t WorkstreamTask, events []WorkstreamTaskEvent, mover PersonRef, record *MovedRecord, to ReviewPlace) (WorkstreamTask, []WorkstreamTaskEvent, error) {
	if ServerAskOpen(t) {
		return t, events, TaskRefused(ErrMovedServerAsk)
	}
	if record != nil && record.handedOnElsewhere(t, mover) {
		return MovedIn(t, movedThread(record.Events, events, nil), mover, nil, to)
	}
	owner := t.Owner
	if record != nil {
		owner = record.Task.Owner
	}
	if mover.ID != "" && owner.Kind == TaskOwnerPerson && NormalizeHandle(owner.ID) == NormalizeHandle(mover.ID) {
		if record != nil {
			events = movedThread(record.Events, events, nil)
		}
		return t, events, nil
	}
	if record != nil {
		kept := record.Task
		t.CameFrom, t.CreatedBy, t.Undoable, t.AnsweredBy = kept.CameFrom, kept.CreatedBy, kept.Undoable, kept.AnsweredBy
		t.SentBack, t.StoppedBy = kept.SentBack, kept.StoppedBy
		t.Assumed = slices.Clone(t.Assumed)
		for i := range t.Assumed {
			t.Assumed[i].OverturnedBy = nil
			if j := slices.IndexFunc(kept.Assumed, func(a TaskAssumed) bool { return a.ID == t.Assumed[i].ID }); j >= 0 {
				t.Assumed[i].OverturnedBy = kept.Assumed[j].OverturnedBy
			}
		}
		events = movedThread(record.Events, events, &mover)
		// Whether the doer it left with would be reviewed where it arrives,
		// for the owner the server kept.
		left := t
		left.DoneBy, left.Owner = kept.DoneBy, owner
		if !sameDoer(t.DoneBy, kept.DoneBy) && owner.Kind == TaskOwnerPerson &&
			(ReviewsAgentWork(kept, record.From.Rules, record.From.People) || ReviewsAgentWork(left, to.Rules, to.People)) {
			return t, events, TaskRefused(ErrMovedDoer)
		}
		if ReviewsAgentWork(kept, record.From.Rules, record.From.People) && (!ReviewsAgentWork(t, to.Rules, to.People) || !to.OwnerEdits) {
			return t, events, TaskRefused(ErrMovedOutOfReview)
		}
	} else {
		if t.CameFrom.Kind == TaskByOrder {
			t.CameFrom = TaskCameFrom{}
		}
		t.CreatedBy, t.Undoable, t.AnsweredBy = mover, nil, nil
		afi := t
		afi.DoneBy = TaskDoneBy{Kind: TaskByAfi}
		byOwner := t.DoneBy.Kind == TaskByPerson && NormalizeHandle(t.DoneBy.ID) == NormalizeHandle(t.Owner.ID)
		if t.DoneBy.Kind != TaskByAfi && !byOwner && ReviewsAgentWork(afi, to.Rules, to.People) {
			return t, events, TaskRefused(ErrMovedDoer)
		}
	}
	return t, events, CheckMovedIn(t, "", to.Rules, to.People)
}

// sameDoer is whether a and b name the same doer, whatever name each shows.
func sameDoer(a, b TaskDoneBy) bool {
	return a.Kind == b.Kind && NormalizeHandle(a.ID) == NormalizeHandle(b.ID) && a.ChatID == b.ChatID && a.Job == b.Job &&
		a.AgentID == b.AgentID && a.Crew == b.Crew && a.CrewID == b.CrewID
}

// ErrMovedOutOfReview refuses moving the owner's Afi work, by anyone but its
// owner, to a project where it would not wait for their review, or where they
// could not answer one.
const ErrMovedOutOfReview = "Afi's work on this task goes to its owner for review, so only they move it where they would not review it"

// ReviewPlace is a project as CheckMoveTo reads it, for whether Afi's work
// waits there for the task's owner: its rules, its number of people, and
// whether the task's owner may edit it.
type ReviewPlace struct {
	Rules      WorkstreamRules
	People     int
	OwnerEdits bool
}

// CheckMoveTo checks t, as a move from one project (from) to another (to)
// would leave it, moved by the person mover. NOR DOES A MOVE BETWEEN
// PROJECTS LAUNDER THE REVIEW (review round 5 of PR 3170): whoever looked
// after the project moved the owner's Afi task into one where nobody reviews
// (one only they were in), it became done there, and they moved it back done.
//   - A task in review stays where its owner answers it, whoever moves it.
//   - Anyone but its owner moves Afi's work only where it is reviewed as it
//     was, by an owner who may edit there, and never in done where it is
//     reviewed (as CheckMovedIn; here where it came from is the server's).
func CheckMoveTo(t WorkstreamTask, mover string, from, to ReviewPlace) error {
	if InReview(t) {
		return TaskRefused(ErrInReview)
	}
	if mover != "" && t.Owner.Kind == TaskOwnerPerson && NormalizeHandle(t.Owner.ID) == NormalizeHandle(mover) {
		return nil
	}
	reviewed := ReviewsAgentWork(t, to.Rules, to.People)
	if ReviewsAgentWork(t, from.Rules, from.People) && (!reviewed || !to.OwnerEdits) {
		return TaskRefused(ErrMovedOutOfReview)
	}
	if reviewed && arrivesDone(t) {
		return TaskRefused(ErrMovedReviewedDone)
	}
	return nil
}
