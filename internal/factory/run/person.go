package run

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// THE PERSON'S HALF OF THE DOORS, AS STORE CHANGES. A factory server owns the
// job's state but runs nothing: a worker that pulls the job runs it with its
// own Runner. When a person presses a verb on the server, these are the writes
// the server makes to the job itself, each the same write the Runner's door
// makes when it holds no run (internal/factory/lease's Doors calls them). The
// state machine stays in loop.go; these only stand a job where a worker's
// runner will pick it up, or where a person sees what they asked.

// QueueItem is a launch with no runner: the job's run is reset and it waits
// in the queue for a worker to pull it.
func QueueItem(it *factory.Item, now time.Time) error {
	if err := launchable(*it); err != nil {
		return err
	}
	if err := strangerWrites(*it); err != nil {
		var refused WriteAccessRefusal
		if errors.As(err, &refused) {
			factory.StampFailure(it, refused.Failure(*it, now))
		}
		return err
	}
	it.State = factory.StateQueued
	it.Failure = nil
	it.Recovery = nil
	it.DoneHow = ""
	it.DoneAt = time.Time{}
	if it.Approval == nil || it.Approval.State != "approving" {
		it.Approval = nil
	}
	it.StopUndo = nil
	it.PublishStatus, it.Publishing = nil, false
	it.PublishError = ""
	it.Question, it.QKind = "", ""
	it.ResetChecks()
	if it.Stream != nil && begun(it.Stream) {
		factory.ClearJobRun(it)
	}
	it.Stream = freshStream(it, now)
	it.Note(now, "Run started")
	loopSay(it, now, "said", "queued")
	return nil
}

// StopItem is a stop with no run to cancel here: the job is new again. A job
// that is not under way refuses, in the Runner's words, and so does one whose
// run already ended on a failure or a stop ([factory.RunEnded]), exactly as
// [Runner.Stop] does.
func StopItem(it *factory.Item, now time.Time) error {
	if it.State == factory.StateShipped && factory.JobState(*it) == "running" {
		stopStored(it, now)
		return nil
	}
	switch it.State {
	case factory.StateQueued, factory.StateRunning, factory.StateNeedsYou, factory.StateLanded:
		stopStored(it, now)
		return nil
	}
	return fmt.Errorf("%s is not running", it.Ref())
}

// StoredPaused says the job's document holds it paused.
func StoredPaused(it factory.Item) bool { return storedPaused(it) }

// ResumeItem takes a paused job that no worker holds off pause and puts it
// back in the queue; the worker that pulls it goes on at the step it stopped in.
func ResumeItem(it *factory.Item, now time.Time) error {
	if err := factory.CheckPersonStop(*it); err != nil {
		return err
	}
	if !storedPaused(*it) {
		return fmt.Errorf("%s is not paused", it.Ref())
	}
	it.Stream.Paused = false
	factory.ClearQueueHold(it)
	it.State = factory.StateQueued
	loopSay(it, now, "said", sayResumed)
	return nil
}

// PauseItem holds a running job that no worker holds. Its work, step and
// conversation stay in place until ResumeItem queues that same step again.
func PauseItem(it *factory.Item, now time.Time) error {
	if it.State != factory.StateRunning || factory.JobState(*it) != "running" || it.Publishing {
		return fmt.Errorf("%s is not running", it.Ref())
	}
	if it.Stream == nil {
		it.Stream = freshStream(it, now)
	}
	it.Stream.Paused = true
	factory.ClearQueueHold(it)
	loopSay(it, now, "said", sayPaused)
	return nil
}

// HoldQueued holds a queued job that no worker holds yet where it is: it
// keeps its place, and no worker takes it until [ResumeItem] lets it go on.
// A Start now waiting on it is withdrawn, because the hold is the later word.
func HoldQueued(it *factory.Item, now time.Time) error {
	if it.State != factory.StateQueued {
		return fmt.Errorf("%s is not queued", it.Ref())
	}
	if it.Stream == nil {
		it.Stream = freshStream(it, now)
	}
	it.Stream.Paused = true
	// Who held it is recorded by the door that knows the caller
	// ([factory.MarkQueueHold]); an earlier holder is not this hold's.
	factory.ClearQueueHold(it)
	it.OverLimit = false
	loopSay(it, now, "said", sayPaused)
	return nil
}

// roundAnswerRefusal rechecks the answer on the job being updated. An
// earlier offer to a manager cannot authorize a different step's decision.
func roundAnswerRefusal(it factory.Item, yes bool, words string) error {
	if it.QKind != factory.QKindOutOfAttempts {
		return nil
	}
	switch factory.OutOfAttemptsChoice(yes, words) {
	case factory.ChoiceAccept:
		if factory.AcceptedByOf(words) == factory.AcceptedByManager {
			return factory.ManagerDecides(it, factory.DecideAccept)
		}
	case factory.ChoiceTryOnceMore:
		if s := it.Stream; s != nil && s.Cur >= 0 && s.Cur < len(s.Phases) {
			return unchangedFollowRefusal(it, s.Phases[s.Cur])
		}
	}
	return nil
}

// AnswerHeld takes the question down from a job a worker holds: the worker's
// runner hears the answer through the lease and logs it. An approve step is
// passed (yes) or sent back to wait (no) here, because only a person's door
// moves it. Passing it stamps the step's finish, which the brief's clock reads.
func AnswerHeld(it *factory.Item, yes bool, now time.Time, words ...string) error {
	if err := factory.CheckPersonStop(*it); err != nil {
		return err
	}
	answerWords := ""
	if len(words) > 0 {
		answerWords = words[0]
	}
	if err := roundAnswerRefusal(*it, yes, answerWords); err != nil {
		return err
	}
	if it.State != factory.StateNeedsYou || strings.TrimSpace(it.Question) == "" {
		return fmt.Errorf("%s is not waiting on you", it.Ref())
	}
	qkind, question := it.QKind, it.Question
	asking := ""
	if it.Asking != nil {
		asking = it.Asking.Stage
	}
	if qkind == factory.QKindSpendStopped {
		it.StopAfterStep = false
		it.Question, it.QKind, it.Asking = "", "", nil
		it.State = factory.StateRunning
		if !yes {
			stopSpendingItem(it, now)
		}
		return nil
	}
	answer := ""
	if len(words) > 0 {
		answer = words[0]
	}
	if qkind == factory.QKindOutOfAttempts && factory.OutOfAttemptsChoice(yes, answer) == factory.ChoiceAccept && !factory.OffersAccept(*it) {
		return AcceptRefusal()
	}
	grantAdditionalRound(it, yes, answer)
	it.State = factory.StateRunning
	it.Question, it.QKind = "", ""
	it.Asking = nil
	s := it.Stream
	if s == nil {
		return nil
	}
	// AN APPROVAL PASSES THE APPROVE STEP IT ANSWERS, wherever the current
	// step points: a record whose current step was moved off the waiting
	// approve step (the owner's #22) still has exactly one approve step
	// waiting, and that is the one the yes is for.
	if qkind == factory.QKindApprove {
		if g := waitingGate(s, asking); g >= 0 {
			s.Cur = g
		}
	}
	if s.Cur < 0 || s.Cur >= len(s.Phases) || s.Phases[s.Cur].State != factory.PhaseWaiting {
		return nil
	}
	if yes && qkind == factory.QKindApprove {
		repairMisfiledGate(s)
	}
	ph := &s.Phases[s.Cur]
	switch {
	case ph.Kind != factory.StageGate && (yes || qkind != factory.QKindApprove || !factory.WaitingToStart(*ph)):
		setPhaseState(ph, factory.PhaseRunning, now)
	case yes:
		setPhaseState(ph, factory.PhaseDone, now)
		factory.StampPassed(it, s.Cur)
		loopSay(it, now, "ok", passedLine(ph.Name, ph.Passed))
	default:
		setPhaseState(ph, factory.PhasePending, now)
	}
	// AN ACCEPT IS RECORDED WHERE IT IS ANSWERED, with who gave it: the
	// worker that holds the job finishes the step, and its report keeps this
	// record ([factory.KeepAcceptance]) but never writes one.
	if qkind == factory.QKindOutOfAttempts && factory.OutOfAttemptsChoice(yes, answer) == factory.ChoiceAccept && ph.Kind != factory.StageGate {
		by := factory.AcceptedByOf(answer)
		factory.AcceptStep(ph, factory.StuckReason(question), by, now)
		nameAccepter(it, ph, by)
	}
	// Who was passing it is spent by any answer to the approval.
	it.Passing = nil
	return nil
}

// Save the grant at the authoritative answer, not only after the worker hears
// it. Repeated delivery is idempotent: the grant is based on the same round.
func grantAdditionalRound(it *factory.Item, yes bool, words string) {
	if it.QKind != factory.QKindOutOfAttempts || factory.OutOfAttemptsChoice(yes, words) != factory.ChoiceTryOnceMore || it.Stream == nil || it.Stream.Cur < 0 || it.Stream.Cur >= len(it.Stream.Phases) {
		return
	}
	ph := &it.Stream.Phases[it.Stream.Cur]
	if ph.Verification == nil || ph.Verification.State != "incomplete" {
		ph.RoundLimit = max(ph.RoundLimit, ph.Round+1)
	}
}

func grantFreshLoop(it *factory.Item, ph *factory.Phase) {
	limit := 1
	for _, st := range it.Stages {
		if st.Name == ph.Name {
			limit = max(st.Max, 1)
			break
		}
	}
	ph.RoundLimit = max(ph.Round, 1) + limit - 1
}

// AnswerUnheld is a person's answer to a question on a job no worker holds. An
// approve question's no is the SEND BACK the warm runner makes (back in
// loop.go): the step before the gate runs again in a new round, the gate waits
// again after it, and the words are kept on the item's notes so that round's
// brief carries them. A yes never passes more than the one gate it answers, and
// nothing here starts a run: the job is queued for a worker to pull. Every
// other question is kept for the step's next round, as KeepAnswer does.
func AnswerUnheld(it *factory.Item, yes bool, words string, now time.Time) error {
	if err := factory.CheckPersonStop(*it); err != nil {
		return err
	}
	if err := roundAnswerRefusal(*it, yes, words); err != nil {
		return err
	}
	if it.QKind == "cap" && factory.IsContinue(yes, words) {
		ReleaseCap(it, now)
		return nil
	}
	if it.QKind == factory.QKindSpendStopped {
		if err := AnswerHeld(it, yes, now, words); err != nil {
			return err
		}
		if yes {
			it.State = factory.StateQueued
		}
		return nil
	}
	if it.QKind == factory.QKindOutOfAttempts && it.State == factory.StateNeedsYou && it.Stream != nil && it.Stream.Cur >= 0 && it.Stream.Cur < len(it.Stream.Phases) {
		i := it.Stream.Cur
		ph := &it.Stream.Phases[i]
		switch factory.OutOfAttemptsChoice(yes, words) {
		case factory.ChoiceCancel:
			// A CANCEL IS THE PERSON'S STOP, as the Stop door's is: the job
			// waits in Backlog and asks nothing. Without the mark it read as
			// a failed job waiting on them ("Stopped by you" in Needs you)
			// once a Start had taken an earlier stop down.
			stopStored(it, now)
			factory.MarkPersonStopped(it)
			it.Asking = nil
			return nil
		case factory.ChoiceSendBack:
			prev := factory.PreviousWork(it.Stream.Phases, i)
			if prev < 0 {
				return fmt.Errorf("there is no previous work step to send back")
			}
			rewindToStep(it, i, prev, factory.SendBackReason(words), now)
		case factory.ChoiceAccept:
			if !factory.OffersAccept(*it) {
				return errors.New(sayNotAcceptable)
			}
			acceptStored(it, i, factory.StuckReason(it.Question), factory.AcceptedByOf(words), now)
			words = ""
		default:
			incomplete := ph.Verification != nil && ph.Verification.State == "incomplete"
			grantAdditionalRound(it, yes, words)
			if !incomplete {
				ph.Round = max(ph.Round, 1) + 1
			}
			setPhaseState(ph, factory.PhasePending, now)
			ph.Chat = ""
			words = factory.RoundNote(words)
		}
		if words = strings.TrimSpace(words); words != "" {
			it.Notes = append(it.Notes, words)
		}
		it.Question, it.QKind, it.Asking = "", "", nil
		it.State = factory.StateQueued
		return nil
	}
	if it.QKind != factory.QKindApprove {
		return KeepAnswer(it, yes, words, now)
	}
	if yes {
		if err := AnswerHeld(it, true, now); err != nil {
			return err
		}
		it.State = factory.StateQueued
		return nil
	}
	if it.State != factory.StateNeedsYou || strings.TrimSpace(it.Question) == "" {
		return fmt.Errorf("%s is not waiting on you", it.Ref())
	}
	gate, prev := factory.ApproveBackTarget(it.Stream)
	if gate < 0 {
		// A shape this does not know: the ordinary no, which asks again.
		if err := AnswerHeld(it, false, now); err != nil {
			return err
		}
		it.State = factory.StateQueued
		return nil
	}
	if prev < 0 {
		// Nothing to send back to: the no is a rejection that ends the job, as
		// the warm runner's is. Take down the question before stopping.
		if err := AnswerHeld(it, false, now); err != nil {
			return err
		}
		stopStored(it, now)
		it.EndRejected("", words, now)
		return nil
	}
	words = strings.TrimSpace(words)
	it.Question, it.QKind = "", ""
	it.Asking = nil
	if words != "" {
		it.Notes = append(it.Notes, words)
	}
	rewindToStep(it, gate, prev, words, now)
	it.State = factory.StateQueued
	return nil
}

// repairMisfiledGate mends the one stored shape older workers wrote: the
// approve question filed against the finished step BEFORE the gate, which left
// that step waiting and the gate pending. It is deliberately narrow, because it
// runs only after a person's yes and must never pass a gate the person did not
// answer: the waiting step must be a non-gate step holding a finished result,
// and the step right after it must be a pending gate. Anything else is left
// exactly as it was and takes the ordinary path.
// passedLine is the run's line for an approve step passed: `approve passed by
// the manager · the plan names two files`, `approve passed by @ada`.
func passedLine(name string, p *factory.Passed) string {
	who := "a person"
	switch {
	case p == nil:
	case p.By == factory.PassedByManager:
		who = "the manager"
	case p.Handle != "":
		who = "@" + strings.TrimPrefix(p.Handle, "@")
	}
	line := name + " passed by " + who
	if p != nil && strings.TrimSpace(p.Why) != "" {
		line += " · " + strings.TrimSpace(p.Why)
	}
	return line
}

// waitingGate is the approve step an approval answers when the current step is
// not a waiting one: the waiting approve step the question names, else the
// only approve step waiting; -1 when the current step already waits or no
// single approve step does.
func waitingGate(s *factory.Stream, stage string) int {
	if s.Cur >= 0 && s.Cur < len(s.Phases) && s.Phases[s.Cur].State == factory.PhaseWaiting {
		return -1
	}
	found := -1
	for i, ph := range s.Phases {
		if ph.Kind != factory.StageGate || ph.State != factory.PhaseWaiting {
			continue
		}
		if stage != "" && ph.Name == stage {
			return i
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	return found
}

func repairMisfiledGate(s *factory.Stream) {
	ph := &s.Phases[s.Cur]
	if ph.Kind == factory.StageGate || ph.Result == nil || !ph.Result.Done || s.Cur+1 >= len(s.Phases) {
		return
	}
	gate := s.Phases[s.Cur+1]
	if gate.Kind != factory.StageGate || gate.State != factory.PhasePending {
		return
	}
	// State only: the step's finish time is kept, and its result and rounds stay.
	ph.State = factory.PhaseDone
	s.Cur++
}

// ReleaseCap takes down the budget question of a job no runner waits on and
// queues it again: its step carries on from where the cap stopped it.
func ReleaseCap(it *factory.Item, now time.Time) {
	it.Question, it.QKind, it.Asking = "", "", nil
	it.State = factory.StateQueued
	if s := it.Stream; s != nil && s.Cur >= 0 && s.Cur < len(s.Phases) && s.Phases[s.Cur].State == factory.PhaseWaiting {
		setPhaseState(&s.Phases[s.Cur], factory.PhaseRunning, now)
	}
}

// KeepAnswer is an answer to a job no worker holds any more: it is kept for
// the step's next round, as the Runner keeps it, and the job is queued again.
func KeepAnswer(it *factory.Item, yes bool, words string, now time.Time) error {
	if err := factory.CheckPersonStop(*it); err != nil {
		return err
	}
	if it.Asking == nil || it.Asking.With != factory.AskedYou {
		return fmt.Errorf("%s is not waiting on you", it.Ref())
	}
	follow, question := followAsks(*it), it.Asking.Question
	if follow {
		if why := factory.FollowInstructionBlock(*it); why != "" {
			return StepControlRefusal(why)
		}
		if strings.TrimSpace(words) == "" {
			return StepControlRefusal("Give Follow PR instructions for the next round.")
		}
	}
	word := answeredWord(loopAnswer{yes: yes, words: strings.TrimSpace(words)})
	if err := keepStored(it, word, now); err != nil {
		return err
	}
	if follow {
		return answerFollow(it, question, word, now)
	}
	if it.State == factory.StateRunning && !storedPaused(*it) {
		it.State = factory.StateQueued
	}
	return nil
}

// followAsks says the question the job waits on is Follow PR's own: a round
// reported that only the person can decide and parked the job on its reason
// ([floorLoop.parkCI]), and no round is left waiting for the answer.
func followAsks(it factory.Item) bool {
	f, pr := it.FollowUp, it.PullRequest
	return it.QKind == "scope" && it.State == factory.StateNeedsYou && !it.Manual &&
		f != nil && f.State == "needs_you" && pr != nil && pr.State == factory.PROpen
}

// answerFollow starts the Follow PR round the person's answer is for.
//
// THE ANSWER TO FOLLOW PR'S QUESTION IS ITS NEXT ROUND'S REQUEST. Kept only as
// a note, it took the asker's name off the job and left the question, the
// state and Follow PR's stop exactly where they were: the job went on asking,
// a second answer was refused as "not waiting on you", and nothing ran
// (2026-11-17). The round is queued as Resume pipeline queues one, with the
// question and the answer as what the person asked for. An answer is the
// person's word for one more round, so a repair count already at its limit
// gives this one.
func answerFollow(it *factory.Item, question, answer string, now time.Time) error {
	f := *it.FollowUp
	f.State, f.BlockedBy, f.EventKey = "watching", "", ""
	if f.Limit > 0 && f.Attempt >= f.Limit {
		f.Attempt = f.Limit - 1
	}
	f.Request = "The person answered Follow PR's question. Question: " + oneLine(question) + " Answer: " + oneLine(answer)
	it.FollowUp = &f
	it.Question, it.QKind = "", ""
	it.State = factory.StateShipped
	if !factory.QueueCIFollowUp(it, now) || it.State != factory.StateQueued {
		return StepControlRefusal("Follow PR could not start another round. Refresh the job and check its current status.")
	}
	return nil
}

// DeclineAskFirst is a no to a job that asked before it starts.
func DeclineAskFirst(it *factory.Item, words string) error {
	return declineAskFirst(it, words, time.Now())
}

// SendBackItem queues a landed job again with one more step, prove.
func SendBackItem(it *factory.Item, words string, now time.Time) error {
	if words = strings.TrimSpace(words); words == "" {
		return errors.New("say what to prove")
	}
	_, err := sendBackStored(it, words, now)
	return err
}

// RecheckItem queues a landed job for a worker to run its checks again.
func RecheckItem(it *factory.Item) error {
	if it.State != factory.StateLanded || it.Stream == nil || len(it.Stream.Phases) == 0 {
		return fmt.Errorf("%s has not landed", it.Ref())
	}
	it.State = factory.StateQueued
	it.PublishStatus, it.Publishing = nil, false
	it.PublishError = ""
	// A recheck is a new run of the checks: an override given for the last one does not carry into it.
	it.Overrides = nil
	return nil
}

// PlanRevisionRefusal is why a plan cannot be sent back right now. It is a
// conflict, never a crash: the job is not, at this revision, a plan with a
// finished step before it, and nothing was written.
type PlanRevisionRefusal string

func (e PlanRevisionRefusal) Error() string { return string(e) }

// The person-facing sentences of [PlanRevision]. They are the factory's, so a
// client shows them whole rather than guessing what a no would have done.
const (
	refusePlanNotWaiting PlanRevisionRefusal = "Not a plan waiting for you."
	refusePlanFirstStep  PlanRevisionRefusal = "This plan has no finished step before it to send back to."
	refusePlanShape      PlanRevisionRefusal = "This plan's run is not in a shape that can be sent back."
)

// PlanRevision refuses a no that would not revise a plan. A plan revision is
// the approve question's no that sends the work back to the finished step
// before it ([factory.PlanSendsBack]); the same no to a plan with no finished
// step before it STOPS the job, and to a run shape nobody recognises only asks
// again, and a no to any other question (a spending limit, an exhausted round
// budget, a start) cancels or declines. None of those is "send the plan back",
// so the typed door refuses all of them and leaves them to the answer route.
func PlanRevision(it factory.Item) error {
	if _, ok := factory.PlanSendsBack(it); ok {
		return nil
	}
	if !factory.PlanWaiting(it) {
		return refusePlanNotWaiting
	}
	if gate, _ := factory.ApproveBackTarget(it.Stream); gate < 0 {
		return refusePlanShape
	}
	return refusePlanFirstStep
}

// sayNotAcceptable refuses an accept the job does not offer.
const sayNotAcceptable = "this step cannot be accepted as it stands: try again, send it back, or stop the job"

// AcceptRefusal is the refusal of an accept the job does not offer.
func AcceptRefusal() error { return errors.New(sayNotAcceptable) }

// acceptStored is the person's accept, written on the item: step i is done
// as it stands, with what was accepted kept on its result
// ([factory.AcceptStep]). It answers the line said about it. The held runner
// makes the same write on its own copy (loop.go's accept).
// nameAccepter names the person on their own accept: the job's person, whose
// answer this is ([factory.Item.Person]), on either path an accept is recorded.
func nameAccepter(it *factory.Item, ph *factory.Phase, by string) {
	if by == factory.AcceptedByOwner && ph.Accepted != nil {
		ph.Accepted.Handle = it.Person()
	}
}

func acceptStored(it *factory.Item, i int, why, by string, now time.Time) string {
	ph := &it.Stream.Phases[i]
	what := factory.AcceptStep(ph, why, by, now)
	nameAccepter(it, ph, by)
	setPhaseState(ph, factory.PhaseDone, now)
	ph.Left = 0
	ph.Note = acceptedNote(what)
	line := ph.Name + " accepted as it stands: " + strings.Join(what, "; ")
	loopSay(it, now, "said", line)
	return line
}

// acceptedNote is the step's own line once accepted: `accepted with 3 failing
// checks`, or `accepted as it stands` when what fell short was not a check.
func acceptedNote(what []string) string {
	checks := 0
	for _, w := range what {
		if strings.HasSuffix(w, " · failed") {
			checks++
		}
	}
	switch {
	case checks == 1:
		return "accepted with 1 failing check"
	case checks > 1:
		return fmt.Sprintf("accepted with %d failing checks", checks)
	}
	return "accepted as it stands"
}
