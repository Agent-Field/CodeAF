package run

import (
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// stepRerunLog is the saved action a resumed runner reports to the manager.
const stepRerunLog = "Rerun from "

// StepControlRefusal identifies a state conflict without changing its person-facing words.
type StepControlRefusal string

func (e StepControlRefusal) Error() string { return string(e) }

// StepControl changes only a recorded run. A rerun keeps completed earlier
// steps and the money already spent; publishing and final jobs cannot rewind.
// words, on a rerun, are the person's for it: kept on the item's notes, which
// every step's brief carries, so trying again or sending work back says what to
// do differently. A stop takes none.
func StepControl(it *factory.Item, name string, rerun bool, words string, now time.Time) error {
	return stepControl(it, name, rerun, words, "", now)
}

// stepControl is [StepControl] with the model a rerun moves the step to: ""
// for the one it had. The log line names a new model, and a step moving to one
// never resumes a conversation the old model held.
func stepControl(it *factory.Item, name string, rerun bool, words, model string, now time.Time) error {
	return stepControlWith(it, name, rerun, words, model, false, now)
}

func stepControlWith(it *factory.Item, name string, rerun bool, words, model string, legacyHosted bool, now time.Time) error {
	if rerun && factory.RecoveryPaused(*it) {
		return StepControlRefusal(factory.DecisionPauseDetail(*it))
	}
	if err := factory.CheckPersonStop(*it); err != nil && (rerun || it.State != factory.StateRunning) {
		return err
	}
	if factory.JobState(*it) == "done" || it.Publishing {
		return StepControlRefusal("finished or publishing jobs cannot change steps")
	}
	s := it.Stream
	if s == nil {
		return StepControlRefusal("step not found")
	}
	index := -1
	for i := range s.Phases {
		if s.Phases[i].Name == name {
			index = i
			break
		}
	}
	if index < 0 {
		return StepControlRefusal("step not found")
	}
	if !rerun && (index != s.Cur || (it.State != factory.StateRunning && it.State != factory.StateNeedsYou && it.State != factory.StateQueued)) {
		return StepControlRefusal("only the current running step can stop")
	}
	failedClaim := it.Failure != nil && it.Failure.Step == name && it.Failure.Next == factory.FailureStopped
	// A ROUND WHOSE RESULTS THE SERVICE REFUSED DID RUN, even when the refused
	// report was the one that said it had begun and the step still reads
	// pending here. Refusing its rerun as "not run yet" left the job with a
	// runner holding results nobody would take and no door that moved it.
	unsaved := it.State == factory.StateNeedsYou && it.QKind == "results_not_saved" && index == s.Cur
	if rerun && s.Phases[index].State == factory.PhasePending && !failedClaim && !unsaved && !legacyHosted {
		return StepControlRefusal("step has not run yet")
	}
	if rerun && it.Cap > 0 && factory.JobLifetimeSpent(*it) >= it.Cap {
		return StepControlRefusal("job budget reached; raise Budget before trying again")
	}
	if rerun {
		if err := unchangedFollowRefusal(*it, s.Phases[index]); err != nil {
			return err
		}
		it.PublishAnyway = nil
		it.Recovery = nil
		previous := s.Phases[index]
		for i := index; i < len(s.Phases); i++ {
			p := s.Phases[i]
			// An extra task that waits after the step keeps its instructions (task.go).
			s.Phases[i] = factory.Phase{Name: p.Name, Kind: p.Kind, Note: p.Note, State: factory.PhasePending,
				RoundCosts: p.RoundCosts, RoundModelCosts: p.RoundModelCosts, Result: p.Result, Task: p.Task}
			if len(p.RoundCosts) > 0 {
				s.Phases[i].Round = p.Round + 1
			}
		}
		// A fresh round retains this step's history and identity. Its nonzero
		// round marks the stream begun, even when retrying the first step, so
		// worker admission revives it without erasing spend or earlier results.
		target := &s.Phases[index]
		// An automatic recovery of this step still rides the quoted model.
		target.RetryModel = previous.RetryModel
		if previous.Result != nil && refusedCheckout(*previous.Result) != nil {
			target.Result = previous.Result
		}
		target.Round = max(previous.Round+1, target.Round, 1)
		grantFreshLoop(it, target)
		target.Rounds = append([]factory.RoundLine(nil), previous.Rounds...)
		if previous.Chat != "" {
			factory.NoteRound(target, factory.RoundLinesMost, factory.RoundLine{Round: previous.Round, Chat: previous.Chat, Summary: previous.Note, At: previous.At, Started: previous.Started})
		}
		if planReportPending(name, previous.Result) && previous.Chat != "" && model == "" {
			target.Chat = previous.Chat
			target.State = factory.PhaseRunning
			target.Carry = append([]string(nil), previous.Carry...)
		}
		if previous.Failure != nil && previous.Round > 0 {
			result := "failed"
			switch previous.Failure.Code {
			case factory.CodeStopped:
				result = "stopped"
			case factory.CodeMachineLost:
				result = "interrupted"
			}
			factory.NoteRound(target, factory.RoundLinesMost, factory.RoundLine{Round: previous.Round, Chat: previous.Chat, Summary: previous.Failure.Detail, Rejected: result == "failed", Result: result, At: previous.Failure.At, Started: previous.Started})
		}
		it.State = factory.StateQueued
		it.Failure = nil
		it.ResetChecks()
		it.PublishError = ""
		it.PublishStatus = nil
		if it.FollowUp != nil {
			f := *it.FollowUp
			f.State, f.Reason = "queued", "Waiting for a runner to retry "+name
			it.FollowUp = &f
		}
		s.Ended = time.Time{}
	} else {
		factory.MarkPersonStopped(it)
		it.State = factory.StateNew
		failure := stoppedByYou(name, s.Phases[index].Round, now)
		it.Failure = failure
		s.Phases[index].State, s.Phases[index].Failure, s.Phases[index].At = factory.PhaseFailed, failure, now
		s.Ended = now
	}
	s.Cur, s.Paused = index, false
	it.Question, it.QKind, it.Asking = "", "", nil
	it.Approval, it.StopUndo = nil, nil
	said := map[bool]string{true: stepRerunLog + name, false: "Stopped step " + name}[rerun]
	if model != "" {
		said += " on " + model
	}
	if words = strings.TrimSpace(words); rerun && words != "" {
		it.Notes = append(it.Notes, words)
		said += ": " + oneLine(words)
	}
	loopSay(it, now, "said", said)
	return nil
}

// EditStepsItem recompiles the unstarted tail after a bounded person edit.
// Completed and current phases retain their results and conversation identity.
func EditStepsItem(it *factory.Item, edit factory.RunEdit, recipe factory.Recipe) ([]string, error) {
	mode := factory.EditBeforeRun
	if lastBegun(it) >= 0 {
		mode = factory.EditInRun
	}
	next, lines, err := factory.Edit(*it, edit, recipe, mode)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, nil
	}
	RelayTail(&next)
	*it = next
	return lines, nil
}

// RelayTail lays the phases of it's run that have not begun again from its
// steps as they stand, after any door changed them (a person's edit, the
// manager's, the factory_item card): A STEP REMOVED LEAVES THE RUN and a step
// moved runs in its new place, whether the job is queued (its phases were
// laid when it was queued) or running. Phases that began keep their results
// and conversations. A job with no run is left as it is.
//
// The runner's own re-lay at each round ([tailPhases]) cannot do this for a
// removed step: it leaves alone a tail holding a phase no step names, which
// is how a send-back's prove looks.
func RelayTail(it *factory.Item) {
	if it.Stream == nil {
		return
	}
	if last := lastBegun(it); last >= 0 {
		it.Stream.Phases = retail(*it, it.Stream.Phases, last)
		return
	}
	it.Stream.Phases = loopPhases(*it)
	it.Stream.Cur = 0
}

// lastBegun is the index of the last phase of it's run that is not pending,
// -1 when none is (or it has no run).
func lastBegun(it *factory.Item) int {
	last := -1
	if it.Stream != nil {
		for i, p := range it.Stream.Phases {
			if p.State != factory.PhasePending {
				last = i
			}
		}
	}
	return last
}

// StepRerun is [StepControl]'s rerun that may also name the model the step
// runs on this time and after: "" keeps the step's own. The step and every
// step after it go back to pending, so an approval after it asks again. A
// model is the person's pick of one conversation step ([factory.RunEdit]'s
// Model), so a check, an approval or a fixed step refuses one, and a refusal
// moves nothing.
func StepRerun(it *factory.Item, name, words, model string, now time.Time) error {
	return StepRerunFrom(it, name, words, model, factory.RerunFromRound, now)
}

// StepRerunFrom is [StepRerun] with the person's scope for it
// ([factory.RerunFromRound], the default, or [factory.RerunFromStart]).
// BOTH KEEP THE EARLIER STEPS, THEIR SPEND AND THE STEP'S OWN HISTORY: every
// earlier try stays in the step's round lines and the new try's number is
// the next one, never round 1 again (a try's receipts are kept by its
// number). From round 1 the new try carries nothing the step's earlier tries
// left for it: no last result and no open conversation, as on the step's
// first round.
func StepRerunFrom(it *factory.Item, name, words, model, from string, now time.Time) error {
	return stepRerunFrom(it, name, words, model, from, false, now)
}

// StepRerunHostedFrom is [StepRerunFrom] on an organization's hosted runner
// route: when the job carries an unused provider ModelQuote (nothing charged
// and no hold), it clears that stale quote, clears RetryModel on the rerun step
// and every phase after it, and undoes any step model copied from that quote
// unless this rerun explicitly names a model.
func StepRerunHostedFrom(it *factory.Item, name, words, model, from string, now time.Time) error {
	return stepRerunFrom(it, name, words, model, from, true, now)
}

func stepRerunFrom(it *factory.Item, name, words, model, from string, clearStaleQuote bool, now time.Time) error {
	if !factory.RerunFromKnown(from) {
		return StepControlRefusal(factory.ErrRerunFrom.Error())
	}
	namedModel := strings.TrimSpace(model)
	model = namedModel
	i := factory.StageIndex(it.Stages, name)
	if model != "" {
		switch {
		case !factory.ModelID(model):
			return StepControlRefusal(factory.ErrModelID.Error())
		case i < 0:
			return StepControlRefusal("step not found")
		case it.Stages[i].Kind == factory.StageCheck || factory.IsApprove(it.Stages[i]):
			return StepControlRefusal(name + " is a check or an approval and runs no model")
		case it.Stages[i].Fixed:
			return factory.FixedRefusal(name)
		}
	}
	if i >= 0 && it.Stages[i].Model == model {
		model = ""
	}
	staleQuote := clearStaleQuote && it.ModelQuote != nil && it.ModelQuote.ChargedUSD == 0 && it.ModelQuote.Hold == ""
	oldQuoteModel := ""
	if staleQuote {
		oldQuoteModel = it.ModelQuote.Model
	}
	if err := stepControlWith(it, name, true, words, model, staleQuote && LegacyQueuedHostedRetryStep(*it) == name, now); err != nil {
		return err
	}
	if from == factory.RerunFromStart {
		freshStart(it, name)
	}
	if model != "" {
		st := &it.Stages[i]
		st.Model, st.By, st.Why = model, factory.ByYou, oneLine(words)
	}
	if staleQuote {
		it.ModelQuote = nil
		for k := it.Stream.Cur; k < len(it.Stream.Phases); k++ {
			it.Stream.Phases[k].RetryModel = ""
			if k == it.Stream.Cur && namedModel != "" {
				continue
			}
			if oldQuoteModel != "" {
				if at := factory.StageIndex(it.Stages, it.Stream.Phases[k].Name); at >= 0 && !it.Stages[at].Fixed && it.Stages[at].Model == oldQuoteModel {
					it.Stages[at].Model = ""
				}
			}
		}
	}
	return nil
}

// freshStart takes off the rerun step what its earlier tries left for the
// next one: its last result (a checkout the factory refused is kept, since
// that refusal stands) and a conversation carried for an unfinished plan
// report, so the try runs as the step's first round did.
func freshStart(it *factory.Item, name string) {
	for i := range it.Stream.Phases {
		p := &it.Stream.Phases[i]
		if p.Name != name {
			continue
		}
		if p.Result != nil && refusedCheckout(*p.Result) == nil {
			p.Result = nil
		}
		if p.Chat != "" {
			p.Chat, p.Carry = "", nil
			p.State = factory.PhasePending
		}
		return
	}
}

// RetryFailedStep prepares an approved retry on a local conversation step.
// The estimate exercises these same rules on a disposable job snapshot.
func RetryFailedStep(it *factory.Item, model string, capUSD float64, now time.Time) error {
	if it.Failure == nil || it.Failure.Step == "" || factory.UnderWay(*it) || factory.RecoveryPaused(*it) {
		return StepControlRefusal("retry needs a settled failed step")
	}
	step := it.Failure.Step
	at := factory.StageIndex(it.Stages, step)
	if at < 0 || kindOf(it.Stages[at]) != factory.StageChat {
		return StepControlRefusal("a quoted model retry needs a failed conversation step")
	}
	left := factory.JobLifetimeSpent(*it) + capUSD
	if it.Cap > 0 && left > it.Cap {
		return StepControlRefusal("the retry cap exceeds the remaining job budget")
	}
	factory.ClearPersonStop(it)
	it.Cap, it.CapChosen = left, true
	if err := StepRerun(it, step, "", model, now); err != nil {
		return err
	}
	p := &it.Stream.Phases[it.Stream.Cur]
	p.RetryModel = model
	// A new approval starts its own conversation even if the chosen model
	// matches the one that previously failed to save a plan's report.
	p.Chat, p.Carry, p.State = "", nil, factory.PhasePending
	return nil
}

// LegacyQueuedHostedRetryStep returns the pending conversation step when it is
// queued with an unused pre-upgrade ModelQuote. A hosted runner cannot enforce
// a provider quote, so a fresh Try again clears that stale quote and requeues
// the step inside the job's own budget.
func LegacyQueuedHostedRetryStep(it factory.Item) string {
	if it.State != factory.StateQueued || it.Failure != nil || factory.RecoveryPaused(it) ||
		it.ModelQuote == nil || it.ModelQuote.ChargedUSD > 0 || it.ModelQuote.Hold != "" ||
		it.Stream == nil || it.Stream.Cur < 0 || it.Stream.Cur >= len(it.Stream.Phases) {
		return ""
	}
	p := it.Stream.Phases[it.Stream.Cur]
	if p.State != factory.PhasePending {
		return ""
	}
	at := factory.StageIndex(it.Stages, p.Name)
	if at < 0 || kindOf(it.Stages[at]) != factory.StageChat {
		return ""
	}
	return p.Name
}

// RetryHostedFailedStep prepares a Try again for a hosted runner whose calls
// are metered against the job's own budget at the organization's model door.
// It keeps the job's existing budget unchanged, clears any stale provider quote
// and retry-model pin, and sets the step's model to the hosted runner's model
// when one is known and the step is not fixed.
func RetryHostedFailedStep(it *factory.Item, model string, now time.Time) error {
	model = strings.TrimSpace(model)
	if model != "" && !factory.ModelID(model) {
		return StepControlRefusal(factory.ErrModelID.Error())
	}
	legacyStep := LegacyQueuedHostedRetryStep(*it)
	step := legacyStep
	if step == "" {
		if it.Failure == nil || it.Failure.Step == "" || factory.UnderWay(*it) || factory.RecoveryPaused(*it) {
			return StepControlRefusal("retry needs a settled failed step")
		}
		step = it.Failure.Step
	}
	at := factory.StageIndex(it.Stages, step)
	if at < 0 || kindOf(it.Stages[at]) != factory.StageChat {
		return StepControlRefusal("a quoted model retry needs a failed conversation step")
	}
	if it.Cap > 0 && factory.JobLifetimeSpent(*it) >= it.Cap {
		return StepControlRefusal("This job has no budget left for a retry. Raise the job's budget and try again.")
	}
	factory.ClearPersonStop(it)
	oldQuoteModel := ""
	if it.ModelQuote != nil {
		oldQuoteModel = it.ModelQuote.Model
	}
	stepModel := model
	if it.Stages[at].Fixed {
		stepModel = ""
	}
	if legacyStep == "" {
		if err := StepRerun(it, step, "", stepModel, now); err != nil {
			return err
		}
	} else if stepModel != "" {
		it.Stages[at].Model, it.Stages[at].By = stepModel, factory.ByYou
	}
	if stepModel == "" && !it.Stages[at].Fixed && oldQuoteModel != "" && it.Stages[at].Model == oldQuoteModel {
		it.Stages[at].Model = ""
	}
	it.ModelQuote = nil
	p := &it.Stream.Phases[it.Stream.Cur]
	p.RetryModel, p.Chat, p.Carry, p.State = "", "", nil, factory.PhasePending
	return nil
}

// QuotedProofSendBack queues a new prove round under the approved model. The
// job's existing budget and any remaining earlier quote still bound the action.
func QuotedProofSendBack(it *factory.Item, model, words string, capUSD float64, now time.Time) error {
	left, err := ProofSendBackBudget(*it)
	if err != nil {
		return err
	}
	if capUSD > left {
		return StepControlRefusal("the proof cap exceeds the remaining approved spend")
	}
	if err := SendBackItem(it, words, now); err != nil {
		return StepControlRefusal(err.Error())
	}
	it.Stream.Phases[it.Stream.Cur].RetryModel = model
	return nil
}

// ProofSendBackBudget is the remaining job and quote budget available for a
// new prove round, or the reason the proof cannot be sent back.
func ProofSendBackBudget(it factory.Item) (float64, error) {
	if it.State != factory.StateLanded || it.Publishing || factory.RecoveryPaused(it) ||
		it.Stream == nil || len(it.Stream.Phases) == 0 {
		return 0, StepControlRefusal("proof send-back needs a landed proof")
	}
	if approval := factory.JobApproval(it); approval != nil && approval.State != "waiting" {
		return 0, StepControlRefusal("this proof already has a decision")
	}
	spent := factory.JobLifetimeSpent(it)
	left := it.Cap - spent
	if q := it.ModelQuote; q != nil {
		if q.Hold != "" {
			return 0, StepControlRefusal("the current proof quote is held")
		}
		left = min(left, q.USD-max(q.ChargedUSD, spent-q.BeforeUSD))
	}
	if !(left > 0) {
		return 0, StepControlRefusal("the proof has no remaining approved spend")
	}
	return left, nil
}
