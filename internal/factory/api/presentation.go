package api

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const ConcurrencySettingsHint = "Change Jobs at once in Settings → Organizations → Your computers."

// WaitingForComputer is a queued job whose work is on a computer that is
// offline or asleep: no runner or Jobs at once setting can start it elsewhere.
const WaitingForComputer = "waiting_for_computer"

// WaitingForAssignee is a queued job with nobody on it on a team
// organization, where every job runs as the person it belongs to, so no
// runner takes it until someone is on it.
const (
	WaitingForAssignee       = "waiting_for_assignee"
	WaitingForAssigneeTitle  = "Waiting for an assignee"
	WaitingForAssigneeDetail = "Nobody is on this job, and jobs here run as the person they belong to. Assign it to someone to start it."
)

// The two holds a Backlog job can wait under with nothing else to say so,
// as [Job.Hold] spells them and as a person reads them. Each detail names the
// one thing that releases it.
const (
	HoldImport         = "import"
	HoldPickUpOff      = "pick_up_off"
	HeldAtImportTitle  = "Held at import"
	HeldAtImportDetail = "It was already open when the factory started watching its repository, so it waits for you. Start runs it."
	PickUpOffTitle     = "Held: pick-up is off"
	PickUpOffDetail    = "Pick up issues is off, so the factory starts no issue by itself. Start runs this one, or turn on Pick up issues on the Jobs tab."
)

// ranInRun says one of the job's steps is part of a run: a job that has run
// is not held at import, whatever its import said.
func ranInRun(j *Job) bool {
	for _, s := range j.Steps {
		if s.InRun {
			return true
		}
	}
	return false
}

// PresentJob is shared by every producer. The service narrows controls using
// its actual doors after caller permissions and runner presence are known.
func PresentJob(j *Job) {
	p := StatePresentation{Kind: j.State}
	switch {
	case j.DoneHow == "closed_locally" && j.Rejection != nil:
		p.Kind, p.Title, p.Detail = "done", "Rejected", endSentence(factory.RejectedWords(j.Rejection.Words))+" Reopen or Run as new to try again."
	case j.DoneHow == "closed_locally":
		p.Kind, p.Title, p.Detail = "done", "Closed", "Closed locally; work and spending kept. Reopen to continue."
	case j.State == StateNeedsYou && j.Reason == "paused":
		p.Kind, p.Title, p.Detail = "paused", "Paused", factory.RecoveryPauseWords
	case j.State == StateNeedsYou && j.Reason == "decision_paused":
		p.Kind, p.Title, p.Detail = "paused", "Paused", factory.DecisionPauseWords
	case j.Recovery != nil && (j.Recovery.State == "waiting" || j.Recovery.State == "queued"):
		p.Kind, p.Title, p.Detail = "waiting_for_runner", "Waiting to retry", j.Recovery.Reason
	case j.Failure != nil:
		// THE ONE LINE A PERSON READS FIRST IS THE FAILURE'S SUMMARY when it
		// has one (the step's own outcome, or the manager's line), and its
		// whole detail otherwise; the detail stays on the failure, whole.
		p.Kind, p.Title, p.Detail = "failed", "Step failed", firstNonBlank(j.Failure.Summary, j.Failure.Detail)
		if j.Failure.Code == factory.CodeStopped {
			p.Title = "Step stopped"
		}
	case j.State != StateDone && j.Desk != nil && j.Desk.PersonStopped != nil && *j.Desk.PersonStopped:
		p.Kind, p.Title, p.Detail = "stopped", "Stopped by you", factory.PersonStopReason
	case j.NeedsYou != nil && j.NeedsYou.Kind == factory.NeedsOutOfAttempts:
		p.Kind, p.Title = "out_of_rounds", "Stuck"
		if j.FollowUp != nil && j.FollowUp.BlockedBy == "verification" {
			p.Title = "Verification needs retry"
		}
		if j.NeedsYou.Question != nil {
			p.Detail = j.NeedsYou.Question.Text
		}
	case j.SpendingLimit != nil:
		p.Kind, p.Title = "spending", "Spending limit reached"
	case j.State == StateRunning && j.Desk != nil && j.Desk.Run != nil && j.Desk.Run.Paused:
		p.Kind, p.Title, p.Detail = "paused", "Paused", "Work and step conversation kept. Resume continues this step."
	case j.State == StateQueued && j.Held:
		p.Kind, p.Title, p.Detail = "held", "Held", "Held in the queue. It starts only when you resume it."
	case j.State == StateQueued && j.StatePresentation.Kind == WaitingForComputer:
		// Nothing starts this job until its computer is back, Start now included.
		p = j.StatePresentation
	case j.State == StateQueued && strings.TrimSpace(j.RunOn) != "":
		// An AgentField job (run_on) takes no runner and no Jobs at once
		// place: Start dispatched it to its node, and it is starting there
		// until the run reports, a few seconds at most.
		node, _, _ := strings.Cut(strings.TrimSpace(j.RunOn), ".")
		p.Title, p.Detail = "Starting", "Starting on AgentField · "+node+"."
	case j.State == StateQueued && j.StatePresentation.Kind == WaitingForAssignee:
		// Jobs here run as the person they belong to, so Start now cannot
		// start an unassigned job either.
		p = j.StatePresentation
	case j.State == StateQueued && j.OverLimit:
		p.Kind, p.Title, p.Detail = "waiting_for_runner", "Starting now", "Starting now, above Jobs at once this one time."
	case j.State == StateQueued || (j.NeedsYou != nil && j.NeedsYou.Kind == factory.NeedsRunnerOffline):
		p.Kind, p.Title = "waiting_for_runner", "Waiting to start"
		if j.State == StateNeedsYou && j.Wait != nil && j.Wait.Who == factory.WaitYou {
			p.Kind, p.Title, p.Detail = StateNeedsYou, "Needs you", j.Wait.Words
		}
		if j.State == StateQueued {
			p.Detail = "Queued. Waiting for an available runner. " + ConcurrencySettingsHint
			// Presence decorates only this read, never the saved job or its version.
			if j.StatePresentation.Kind == "waiting_for_capacity" {
				p = j.StatePresentation
			}
		}
	case j.State == StateRunning:
		p.Title = "Running"
		for _, step := range j.Steps {
			if step.State != StepRunning || step.Verification == nil || len(step.Verification.Checks) == 0 {
				continue
			}
			p.Kind, p.Title = "verifying", "Waiting for checks"
			p.Detail = step.Name + ": " + step.Verification.Checks[0].Purpose + " is running. Waiting does not use a model turn."
			break
		}
	case j.State == StateNeedsYou && j.NeedsYou != nil && j.NeedsYou.Kind == factory.NeedsApproveStep && j.NeedsYou.Step != "":
		// A MANUAL HOLD SAYS WHICH STEP IS NEXT, in a person's words, never
		// the machine reason it is filed under.
		p.Title, p.Detail = "Needs you", j.NeedsYou.Step+" is next · waiting for you to go on"
	case j.State == StateNeedsYou:
		p.Title, p.Detail = "Needs you", j.Reason
		if j.Wait != nil && j.Wait.Who == factory.WaitYou && j.Wait.Words != "" {
			p.Detail = j.Wait.Words
		}
	case j.State == StateDone && j.DoneHow == "answered" && nothingChanged(j):
		// A RUN THAT CHANGED NOTHING SHIPPED NOTHING, and its read says so in
		// plain words where a person looks first: done, with no pull request,
		// and the reason ([factory.AgentFieldNothingToChange]).
		p.Title, p.Detail = "Nothing to change", factory.AgentFieldNothingToChange
	case j.State == StateDone && j.PR != nil && j.PR.State != factory.PRMerged && emptyPR(j.PR):
		// AN EMPTY PULL REQUEST SHIPPED NOTHING (live e2e round 9, #315):
		// the job reads as nothing to change, with no Merge, whether the
		// factory has closed the pull request yet or not.
		p.Title, p.Detail = "Nothing to change", factory.EmptyPRDetail
	case j.State == StateDone:
		p.Title = "Done"
	case j.State == StateBacklog && strings.TrimSpace(j.Repo) == "" && strings.TrimSpace(j.RunOn) == "":
		// Outside work no rule or person has given a repository yet: the
		// launch refuses it ([factory.NoRepoRefusal]), so its read says why.
		// A job an AgentField reasoner runs (run_on) needs none, so it waits
		// as ordinary backlog.
		p.Title, p.Detail = factory.NoRepoTitle, factory.NoRepoDetail
	case j.State == StateBacklog && j.SetupHeld && !ranInRun(j):
		// A HOLD SAYS ITS REASON, so an issue held at import never looks like
		// one held for any other reason (blackmac team run, #337).
		p.Title, p.Detail = HeldAtImportTitle, HeldAtImportDetail
		j.Hold = HoldImport
	case j.State == StateBacklog:
		p.Title = "Backlog"
	}
	j.StatePresentation = p
	publishing := j.Publishing != nil && (j.Publishing.State == "queued" || j.Publishing.State == "pushing")
	j.Controls = JobControls{ChangeAssignee: j.Can.ChangeAssignee, Timeline: len(j.Steps) > 0,
		GiveBack: j.Manual && j.State != StateDone && !publishing}
}

// endSentence is s ending its sentence once: a full stop is added unless the
// words already end in one, or in ! ? or …, so a person's own "Too broad."
// never reads "Too broad.." (live A+B run 2, E3).
func endSentence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "…") {
		return s
	}
	return s + "."
}

// nothingChanged says one of the job's steps ended saying its run made no
// change ([factory.AgentFieldNothingToChange] is its whole output).
func nothingChanged(j *Job) bool {
	for _, st := range j.Steps {
		if strings.TrimSpace(st.Result) == factory.AgentFieldNothingToChange || st.Report != nil && strings.TrimSpace(st.Report.Output) == factory.AgentFieldNothingToChange {
			return true
		}
	}
	return false
}

// PlainStepNotes puts each agentfield step's label where its note would
// otherwise name its reasoner: such a step's note is the pipeline file's
// `<node>.<reasoner>` ("swe-planner.build_issue"), a name only the file needs,
// and a person reading the step's details reads the step as its label. IT IS
// FOR A READER'S JOB ONLY: a worker's report carries the note back as the
// step's, so the stored note is never changed.
func PlainStepNotes(j *Job) {
	// The worker needs the exact scope. Keep local commands and paths out
	// of the extra follow-up metadata shown to a reader.
	if f := j.FollowUp; f != nil && len(f.Unmeasured) != 0 {
		reader := *f
		reader.Unmeasured = nil
		j.FollowUp = &reader
	}
	for i := range j.Steps {
		s := &j.Steps[i]
		note := strings.TrimSpace(s.Note)
		if note == "" || (s.Kind != string(factory.StageAgentField) && s.RunKind != string(factory.StageAgentField)) {
			continue
		}
		if _, err := factory.AgentFieldTargetWord(note); err != nil && note != strings.TrimSpace(s.Target) {
			continue
		}
		s.Note = strings.TrimSpace(s.Label)
	}
}

// emptyPR says the pull request on the wire was read on its head as a change
// of no files ([factory.PRChangesNothing]).
func emptyPR(pr *PR) bool {
	return pr.HeadSHA != "" && pr.FilesHead == pr.HeadSHA && pr.FilesTotal == 0 && len(pr.Files) == 0
}

// PresentMainAgentHold shows a reader a job whose main agent holds its stop
// (factory's handoff.go) as WORKING, with the one line that says so, and
// answers whether it did.
//
// A STOP THE MAIN AGENT MAY SETTLE IS NOT YET THE PERSON'S. The app draws its
// cards and counts from the job's state, its needs_you, its failure and its
// publish error, so a stop left on the wire as it is stored flashed a card and
// a notification for something the main agent then settled a minute later.
// While the handoff stands those are taken off what a reader is sent, and
// state_presentation says [factory.MainAgentDeciding]; `wait` and `offers`
// still say the whole truth (wait.who main_agent, and what the person and the
// agent may press). When the handoff ends the job is sent as it is stored, a
// stop its person holds.
//
// IT IS FOR A READER'S JOB ONLY, as [PlainStepNotes] is: a worker is sent the
// job as it is stored, and nothing saved is changed.
func PresentMainAgentHold(j *Job) bool {
	if j.Wait == nil || j.Wait.Who != factory.WaitMainAgent || j.State != StateNeedsYou {
		return false
	}
	// The reason is a running job's: its pull request's, or its step's
	// ([factory.JobReason]).
	j.State, j.Reason = StateRunning, "step"
	if j.PR != nil {
		j.Reason = "github"
	}
	j.NeedsYou, j.Failure, j.PublishError, j.AutonomyWhy = nil, nil, "", ""
	j.Ready, j.Gate = false, ""
	if f := j.FollowUp; f != nil && f.State == "needs_you" {
		cp := *f
		cp.State, cp.BlockedBy = "running", ""
		j.FollowUp = &cp
	}
	j.StatePresentation = StatePresentation{Kind: StateRunning, Title: "Running", Detail: factory.MainAgentDeciding}
	return true
}

// RegroupNeedsYou reads the queue's needs-you groups again from its jobs, for
// a queue whose jobs were presented after it was made ([PresentMainAgentHold]).
func RegroupNeedsYou(q *Queue) {
	q.NeedsYou = groupNeedsYou(q.Jobs)
}
