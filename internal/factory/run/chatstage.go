package run

// THE CHAT EXECUTOR: A STAGE IS A CONVERSATION.
//
// A chat stage runs as one ordinary conversation, made in the item's team and
// opened with a brief compiled from the stage's ask, the item, the notes and
// what the stages before it reported. The conversation works the way any
// conversation does — it reads, changes, runs, and hands parts to tasks — and
// it ends its round by calling `stage_result` (internal/session's
// tools_stage.go), which reaches the [StageDoor] this file hands it.
//
// ── THE LAWS THIS FILE APPLIES ──
//
//   - THE BRIEF IS NEVER TRUSTED; THE RESULT IS READ BY CODE. This executor
//     hands back what the conversation reported and nothing more. Whether the
//     stage met its `until` is the loop's [factory.Met], asked of this result.
//
//   - A ROUND ENDS WHEN THE STEP STOPS, WITH ITS LAST REPORT. Nothing in the
//     conversation decides the stage is finished: it has no goal owner
//     (internal/session's newPrincipalFor), so it works until it is idle. Every
//     `stage_result` it calls replaces the one before, so a step that reported
//     early and went on working is judged on what it said last. One that stops
//     without reporting is asked again, then made to report, and in the end
//     reported for (stagereport.go), because a model that forgot the closing
//     call has almost always done the work. Only when all of that comes back
//     empty is the round Done:false with [stageNoReport] as its output, which
//     meets no until. [StageWall] bounds the whole round.
//
//   - A CANCELLED CTX IS A STOP OR A PAUSE, and the round returns no result:
//     the conversation is closed, which interrupts a turn still in flight.
//
//   - THE MAKER IS NOT THIS FILE'S. Making a conversation in a team is the
//     talk lane's machinery (cmd/codeaf's factory_talk.go); cmd/codeaf builds
//     the real [ConversationMaker] on it, and this package carries only the
//     interfaces and [FakeMaker] for tests. A live-model proof belongs in
//     internal/e2e, behind the e2e tag, once that maker exists.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/approval"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/verification"
)

// StageDoor is what a stage conversation reports through. It is spelled
// exactly as internal/session's StageDoor is, so the value the executor builds
// is the session's door without either package importing the other.
type StageDoor interface {
	Report(ctx context.Context, result factory.StageResult) error
	Edit(ctx context.Context, edit factory.PlanEdit) error
}

// ConversationSpec is everything the maker needs to open one stage round.
type ConversationSpec struct {
	// JobContext owns optional work that may outlive this stage conversation.
	JobContext    context.Context
	ProcessMarker string
	PendingSpend  func() func()
	// VerifyRepair makes successful PR-repair reports pass the concrete receipt guard.
	// Read-only readiness reviews retain their separate current-PR snapshot contract.
	VerifyRepair      bool
	VerifyChecks      bool
	VerificationStage string
	// BaselineCommit is the pinned issue base when the Test policy allows a comparison.
	BaselineCommit string
	// AcceptedFailures are the shortfalls the owner accepted on earlier steps
	// ([factory.AcceptedFailures]), word for word. The step's guard does not
	// count a check that fails in exactly these words against it.
	AcceptedFailures []string

	Item factory.Item
	// Team is the item's team id (its Stream's Room), "" when the item has none
	// yet; the maker makes it then, under the one `factory` team, the way the
	// talk lane does.
	Team string
	// Name is the conversation's name: `#12 · review`, or `#12 · review 1/2`
	// when the stage may run more than one round.
	Name string
	// Handle is the conversation's address in the item's team, given once and
	// never chosen again: the stage's own name, `review`, and `review2` for its
	// second round's conversation ([stageHandle]). "" leaves the team to guess.
	Handle string
	// Dir is the repository's checkout, "" when unknown.
	Dir string
	// Brief is the conversation's opening ([stageBrief]). The maker seeds it and
	// starts the first turn on it.
	Brief string
	// Model is the model the conversation opens on: the job's own
	// (Item.Model), "" for the default the maker's launch already carries.
	Model           string
	AutomaticModels *bool
	// FactoryModel is the factory's default model the job was queued under
	// (Item.FactoryModel), "" for none. The maker opens on it only when Model
	// is "" and its launch is not pinned to one model for every task.
	FactoryModel string
	Effort       string
	// StepEffort is the step's own effort word (cheap, strong or ""): with
	// no model of the step's or the job's, the maker opens the step on the
	// model that effort runs on, before the factory's default.
	StepEffort string
	// Resume is the transcript of a conversation to reopen instead of making
	// one, "" for a new one. The maker then continues it with Brief as a
	// carry-on note (internal/session's CarryOn), joins no team (it is a
	// member already), and the person's chat is the same chat.
	Resume string
	// Stage is the door the conversation's `stage_result` and `plan_edit`
	// reach. The maker sets it as the conversation's session door
	// (session.Config.Stage) and on nothing else.
	Stage StageDoor
	// SyncPRBase is available only on the existing PR's repair conversation.
	SyncPRBase func(context.Context) (string, error)
	// Progress receives committed model prose, not tool captions or reasoning.
	Progress     func(line string)
	Verification func(*factory.StepVerification)
	// Copies receives the step's fanned-out copies as the conversation hands
	// them out as tasks and they end; nil for a step that does not fan out.
	Copies func(factory.StepCopies)
	// Checks receives the checks the conversation ran and saw end this round.
	Checks func(factory.StepChecks)
}

// Conversation is one open stage conversation.
type Conversation interface {
	// Send hands the person's words to the conversation while it runs.
	Send(ctx context.Context, words string) error
	// Note hands codeaf's own words to the conversation, as the next turn when
	// it is idle. The chat shows them as codeaf's, never as the person's.
	Note(ctx context.Context, words string) error
	// Wait returns when the conversation is idle: its turn has ended AND
	// nothing it handed out is still running, because a conversation that
	// spread its work over tasks ends its turn and is woken by their landings.
	// A non-nil error is a turn that could not go on.
	Wait(ctx context.Context) error
	// Captions is the conversation's running account, one line at a time, for
	// the item's stream. A nil channel is a conversation that says nothing.
	Captions(ctx context.Context) <-chan string
	// ID names the conversation so the phase strip can open it.
	ID() string
	// Close lets go of the conversation and interrupts a turn still in flight.
	// The conversation itself stays where it was made, to be opened.
	Close()
}

// ConversationMaker opens stage conversations.
type ConversationMaker interface {
	Open(ctx context.Context, spec ConversationSpec) (Conversation, error)
}

// spender reports spending since this conversation was opened. A conversation
// with SpendRecorded instead supplies the live meter's whole round receipt.
type spender interface {
	Spent() float64
}

// modeler is what a conversation may also do: say which model it is on, and
// switch to another for its next turn, as a person's pick does in any chat.
type modeler interface {
	Model() string
	SetModel(model string)
}

// The sentences this file writes. stageNoReport is the output of a round
// that ended without `stage_result` however it was asked (stagereport.go);
// the brief's last line is briefClosing.
const (
	stageNoReport   = "the stage ended without reporting"
	briefClosing    = "End by calling stage_result with your final result."
	briefNoTeamPost = "You have no team_post tool; report through stage_result only."
	briefAsk        = "Ask the item's manager, through ask, only what the brief and the checkout do not settle, and wait for its answer."
	stageNoMaker    = "codeaf cannot open a conversation for a stage here"
	// stageWalled is the output of a round [StageWall] ended before it reported.
	stageWalled       = "the step ran for its whole allowance without reporting"
	steerNotDelivered = "your words did not reach the stage: "
	// stageCarryOn is the note a paused stage is carried on with; the maker
	// puts the carry-on lead on it so the chat shows it as codeaf's, not the
	// person's. stageNoResume is the log line when the chat cannot be reopened.
	stageCarryOn  = "You were paused and the person has run you again. Carry on with this stage from exactly where you stopped, in this same conversation; do not start over. " + briefClosing
	stageNoResume = "the stage's chat could not be reopened, starting it again: "
	// stageWhilePaused leads what was answered while the stage was paused.
	stageWhilePaused = "While you were paused, your question was answered: "
)

// carryOnBrief is the note a paused stage is carried on with: [stageCarryOn],
// with what was answered while it was paused before its closing line.
func carryOnBrief(lines []string) string {
	var kept []string
	for _, l := range lines {
		if l = oneLine(l); l != "" {
			kept = append(kept, l)
		}
	}
	if len(kept) == 0 {
		return stageCarryOn
	}
	head := strings.TrimSuffix(stageCarryOn, briefClosing)
	return head + stageWhilePaused + strings.Join(kept, "; ") + ". " + briefClosing
}

// briefBodyMost is how much of the item's body the brief carries, in
// characters: the whole of what the source keeps, so a pull request's claims
// at the end of its body reach the step.
const briefBodyMost = 6000

// briefLastMost is how much of the last round's report a later round's brief
// carries, in characters. It was 1,500 until 2026-10-20, which cut a review's
// list of what it found partway through the first few findings.
const briefLastMost = 4000

// StageWall is the most one round of a chat stage runs for. The runner owns it
// because nothing inside the conversation does: a stage has no goal owner to
// spend a wall against. cmd/codeaf hands the same figure to the conversation as
// its budget, so what it hands out to tasks is bounded by it too.
const StageWall = 2 * time.Hour

// stageWall is [StageWall], a variable so tests do not wait it out.
var stageWall = StageWall

// PlanReportWindow bounds closing an already-idle Plan, independently of the
// work wall. A missing report must not leave a drafted plan working overnight.
const PlanReportWindow = 2 * time.Minute

var planReportWindow = PlanReportWindow

// NewChatExecutor is the executor for [factory.StageChat] stages, opening each
// round's conversation through maker.
func NewChatExecutor(maker ConversationMaker) Executor {
	return chatExecutor{maker: maker}
}

type chatExecutor struct {
	maker ConversationMaker
}

// stageModel is the model a round opens on: the step's own pick
// (factory.Stage.Model), else the job's (Item.Model), else "" for the default
// the maker's launch already carries.
func stageModel(job Job) string {
	if m := strings.TrimSpace(job.Stage.Model); m != "" {
		return m
	}
	return strings.TrimSpace(job.Item.Model)
}

// stageAutomatic is whether the round may choose models itself: never on a
// step whose model the person picked, else as the job says.
func stageAutomatic(job Job) *bool {
	if strings.TrimSpace(job.Stage.Model) != "" {
		off := false
		return &off
	}
	return job.Item.AutomaticModels
}

// planFilesMissing is a finished plan report that needs its one bounded
// correction attempt. Other steps and unfinished reports keep their own path.
func planFilesMissing(job Job, result factory.StageResult) bool {
	return strings.EqualFold(stageLabel(job.Stage), planStep) && result.Done && !result.Checkpoint && result.PlanFiles() == nil
}

// Run opens the round's conversation, forwards steering and captions while it
// works, and answers the last thing it reported, or the report made for it.
func (e chatExecutor) Run(ctx context.Context, job Job) (factory.StageResult, error) {
	if e.maker == nil {
		return factory.StageResult{}, errors.New(stageNoMaker)
	}
	// The scratch folder the brief names exists before the step reads it.
	makeScratch(job.Dir)
	door := newStageDoor()
	door.ask, door.stage = job.Ask, job.Stage
	door.areas, door.keep = []string{job.Dir, ScratchDir(job.Dir)}, job.KeepClaimFile
	if f := job.Item.FollowUp; f != nil && f.Kind == "readiness" && f.Readiness != nil {
		door.readinessHead = f.Readiness.Head
	} else if p := job.Item.PullRequest; factory.IsCIRepairStage(job.Stage) && p != nil && p.FeedbackTracked {
		door.feedbackHead = p.HeadSHA
	}
	log := job.Log
	if log == nil {
		log = func(string) {}
	}
	spec := ConversationSpec{
		JobContext:        job.Lifetime,
		ProcessMarker:     job.ProcessMarker,
		PendingSpend:      job.PendingSpend,
		Item:              job.Item,
		Team:              itemTeam(job.Item),
		Name:              stageChatName(job),
		Handle:            stageHandle(job),
		Dir:               job.Dir,
		Brief:             stageBrief(job) + ciFollowUpBrief(job) + followProgressBrief(job),
		Model:             stageModel(job),
		AutomaticModels:   stageAutomatic(job),
		FactoryModel:      strings.TrimSpace(job.Item.FactoryModel),
		Effort:            job.Item.Effort,
		StepEffort:        job.Stage.Effort,
		Stage:             door,
		VerificationStage: job.Stage.Name,
		BaselineCommit:    testBaselineCommit(job),
		AcceptedFailures:  factory.AcceptedFailures(job.Item),
		VerifyChecks:      checksVerification(job.Stage),
		VerifyRepair:      factory.IsCIRepairStage(job.Stage) && (job.Item.FollowUp == nil || job.Item.FollowUp.Kind != "readiness"),
		Progress:          job.Progress,
		Verification:      job.Verification,
		Copies:            job.Copies,
		Checks:            job.Checks,
	}
	if job.SyncPRBase != nil {
		spec.SyncPRBase = func(toolCtx context.Context) (string, error) {
			actionCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop := context.AfterFunc(toolCtx, cancel)
			defer stop()
			if err := toolCtx.Err(); err != nil {
				return "", err
			}
			return job.SyncPRBase(actionCtx)
		}
	}
	var conv Conversation
	var err error
	// A PAUSED STAGE CARRIES ON IN ITS OWN CHAT. A chat that cannot be
	// reopened is said so and the stage opens a new one on the whole brief,
	// rather than failing a round the person only paused.
	if job.Resume != "" {
		resume := spec
		resume.Resume, resume.Brief = job.Resume, resumedStageBrief(job)
		if conv, err = e.maker.Open(ctx, resume); err != nil {
			if ctx.Err() != nil {
				return factory.StageResult{}, ctx.Err()
			}
			log(stageNoResume + oneLine(err.Error()))
			conv = nil
		}
	}
	if conv == nil {
		if conv, err = e.maker.Open(ctx, spec); err != nil {
			return factory.StageResult{}, err
		}
	}
	defer conv.Close()
	var verificationStopped <-chan string
	if guarded, ok := conv.(interface{ VerificationStopped() <-chan string }); ok {
		verificationStopped = guarded.VerificationStopped()
	}
	if job.Opened != nil {
		job.Opened(conv.ID())
	}
	captions := conv.Captions(ctx)
	steer, selections := job.Steer, job.ModelSelections
	stepMessages := job.StepMessages
	idle := make(chan error, 1)
	go func() { idle <- conv.Wait(ctx) }()

	caption := func(line string) {
		if line = oneLine(line); line != "" {
			log(line)
		}
	}

	reportCtx := ctx
	var reportDone <-chan struct{}
	reportExpired := false
	var waitErr error
	asker := stageAsker{job: job}
	walled := false
	corrections := 0
	planFilesAsked := false
	var idleFailure *factory.StageResult
	wall := time.NewTimer(stageWall)
	defer wall.Stop()
loop:
	for {
		select {
		case reason := <-verificationStopped:
			log(reason)
			break loop
		case <-ctx.Done():
			return factory.StageResult{}, ctx.Err()
		case words, ok := <-steer:
			if !ok {
				steer = nil
				continue
			}
			if words = strings.TrimSpace(words); words == "" {
				continue
			}
			priorReports := door.result().Reports
			if err := conv.Send(ctx, words); err != nil {
				log(steerNotDelivered + oneLine(err.Error()))
			} else {
				door.invalidateCompletion(priorReports)
			}
		case req, ok := <-stepMessages:
			if !ok {
				stepMessages = nil
				continue
			}
			if req.Step != job.Stage.Name || (req.Round != 0 && req.Round != max(job.Round, 1)) {
				req.Done <- factory.ErrStepNotRunning
				continue
			}
			priorReports := door.result().Reports
			err := conv.Send(ctx, req.Words)
			if err == nil {
				door.invalidateCompletion(priorReports)
			}
			req.Done <- err
		case selection, ok := <-selections:
			if !ok {
				selections = nil
				continue
			}
			if selection.Automatic != nil {
				door, ok := conv.(interface{ SetAutomaticModels(bool) error })
				// This is a control request, not the step's execution result.
				// A one-model lock (or an older conversation without this door)
				// must not terminate useful work or discard a valid model pick.
				if !ok {
					log("Model policy change not applied: this step cannot change automatic model selection.")
				} else if err := door.SetAutomaticModels(*selection.Automatic); err != nil {
					log("Model policy change not applied: " + oneLine(err.Error()))
				}
			}
			// A STEP WITH ITS OWN MODEL KEEPS IT: a model chosen for the whole
			// job is for the steps the person did not pick one for.
			if m, ok := conv.(modeler); ok && strings.TrimSpace(selection.Model) != "" && strings.TrimSpace(job.Stage.Model) == "" {
				m.SetModel(strings.TrimSpace(selection.Model))
			}
		case line, ok := <-captions:
			if !ok {
				captions = nil
				continue
			}
			caption(line)
		case <-reportDone:
			reportExpired = true
			waitErr = errors.New("Plan report recovery timed out; the existing draft and decisions are retained. Try again to finish reporting.")
			break loop
		case <-wall.C:
			walled = true
			break loop
		case waitErr = <-idle:
			// THE ROUND ENDS WHEN THE STEP STOPS, NOT WHEN IT FIRST REPORTS. A step
			// that reported and went on working is waited on until it is idle,
			// however long that takes inside the wall, and its last report stands;
			// one that is idle with nothing reported is asked again (stagereport.go)
			// until there is nothing left to ask. A spending limit is never asked
			// past: the turn it would start is refused before it begins.
			var refused *approval.ProfileReadFailure
			if errors.As(waitErr, &refused) {
				idleFailure = &factory.StageResult{Exit: 1, Output: refused.Error()}
				break loop
			}
			if _, stopped := spendStopOf(waitErr); stopped {
				break loop
			}
			if (door.empty() || door.result().Checkpoint) && checksVerification(job.Stage) {
				if receipts, ok := conv.(executionReporter); ok {
					notes, _, _ := reportExecutionNotes(receipts, door.result())
					if exit, failed := terminalCheckFailure(notes, spec.BaselineCommit); failed {
						idleFailure = &factory.StageResult{Done: false, Exit: exit, Output: "A required check failed; its measured result is retained."}
						break loop
					}
				}
			}
			if !door.empty() && !door.result().Checkpoint && ctx.Err() == nil && corrections < stageVerificationCorrections {
				if receipts, ok := conv.(executionReporter); ok && checksVerification(job.Stage) {
					notes, _, _ := reportExecutionNotes(receipts, door.result())
					if reason := verificationReason(factory.StageResult{Notes: notes}); reason != "" {
						res := door.result()
						if res.Done && (res.Repair == nil || (res.Repair.Decision != "needs_you" && res.Repair.Decision != "needs_repair")) {
							corrections++
							words := "The execution guard found an unresolved check, not a user decision: " + reason + ". Correct the command or environment and re-run the same relevant check. Inspect real check exits independently of output-counting grep. Preserve this step's purpose and report again through stage_result; do not invent a code change to satisfy the guard."
							if spec.BaselineCommit != "" {
								words += " If the failing Go test may predate the change, measure the same direct go test -json -count=1 invocation in the job checkout and a clean worktree at " + spec.BaselineCommit + "."
							}
							priorReports := door.result().Reports
							if err := conv.Note(ctx, words); err == nil {
								door.invalidateCompletion(priorReports)
								log("Checking the reported result: correcting an execution problem automatically.")
								go func() { idle <- conv.Wait(ctx) }()
								continue
							}
						}
					}
				}
			}
			// A missing plan list uses one existing correction attempt. Keep the
			// original report if it still cannot supply one, so the plan gate can
			// explain the unknown list and ask the person without losing the draft.
			if !planFilesAsked && corrections < stageVerificationCorrections && ctx.Err() == nil && planFilesMissing(job, door.result()) {
				planFilesAsked = true
				corrections++
				if conv.Note(ctx, "The factory could not read a valid plan file list. Keep your plan and call stage_result once more with files: an array of every repository-relative path you will touch or add. Do not guess if the list is unknown; report files: [] instead. "+briefPlanFiles) == nil {
					go func() { idle <- conv.Wait(ctx) }()
					continue
				}
			}
			if (!door.empty() && !door.result().Checkpoint) || ctx.Err() != nil {
				break loop
			}
			if _, stopped := spendStopOf(waitErr); stopped {
				break loop
			}
			if reportDone == nil && strings.EqualFold(stageLabel(job.Stage), planStep) {
				// Set once (reportDone guards it), so this defer runs once, at return.
				var reportCancel context.CancelFunc
				reportCtx, reportCancel = context.WithTimeout(ctx, planReportWindow)
				defer reportCancel()
				reportDone = reportCtx.Done()
			}
			line, ok := asker.next(reportCtx, conv, waitErr)
			if !ok {
				break loop
			}
			log(line)
			go func() { idle <- conv.Wait(ctx) }()
		}
	}
	if ctx.Err() != nil {
		return factory.StageResult{}, ctx.Err()
	}
	// WHAT WAS ALREADY SAID IS STILL LOGGED: a caption sent just before the turn
	// ended is in the channel, not lost.
	for drained := false; captions != nil && !drained; {
		select {
		case line, ok := <-captions:
			if !ok {
				drained = true
			} else {
				caption(line)
			}
		default:
			drained = true
		}
	}
	res := door.result()
	if idleFailure != nil {
		idleFailure.Edit = res.Edit
		res = *idleFailure
	} else if door.empty() || res.Checkpoint || walled {
		made, line := factory.StageResult{Output: stageNoReport}, ""
		if walled {
			made.Output = stageWalled
			if checksVerification(job.Stage) {
				made.ExecutionBlocked = "check_wait_timeout"
			}
		} else if reportExpired {
			made.Output = waitErr.Error()
		} else {
			made, line = unreported(reportCtx, conv, job, spec.Brief, waitErr, walled)
		}
		if ctx.Err() != nil {
			return factory.StageResult{}, ctx.Err()
		}
		if line != "" {
			log(line)
		}
		if checksVerification(job.Stage) && made.ExecutionBlocked == "" {
			made.ExecutionBlocked = "report_incomplete"
		}
		made.Edit = res.Edit
		res = made
	}
	// A final successful result survives optional work charged as the turn
	// settles. The next stage still reads the complete live job spend.
	if stop, ok := spendStopOf(waitErr); ok && !(stop.Job && stop.Memory && !stop.Daily && res.Done) {
		res.JobBudgetStopped = stop.Job
		res.Reports, res.Inferred = 0, false
		res.Done, res.Exit, res.Output = false, 1, stop.Error()
	}
	res.VerificationFailureKey = ""
	if receipts, ok := conv.(executionReporter); ok {
		notes, tests, failureKey := reportExecutionNotes(receipts, res)
		// RED CHECKS ARE COMPARED WITH THE BASE BEFORE ANYONE IS ASKED ABOUT
		// THEM. Where the step's rule allows failures the base already has, the
		// factory runs each failing Go test itself on the checkout and on the
		// base (the maker's MeasureBase). What it clears no longer blocks the
		// step, whatever the step managed to show by itself.
		measured := 0
		_, spendCut := spendStopOf(waitErr)
		if m, ok := conv.(baseMeasurer); ok && checksVerification(job.Stage) && spec.BaselineCommit != "" && !spendCut && !res.JobBudgetStopped && notesBlock(notes) {
			log("comparing the failing checks with the base commit")
			if n, err := m.MeasureBase(ctx, spec.BaselineCommit); err != nil {
				log("the base comparison did not finish: " + oneLine(err.Error()))
			} else if n > 0 {
				measured = n
				notes, tests, failureKey = reportExecutionNotes(receipts, res)
			}
			if ctx.Err() != nil {
				return factory.StageResult{}, ctx.Err()
			}
		}
		res.Notes = append(res.Notes, notes...)
		if measured > 0 && checksVerification(job.Stage) && verificationReason(res) == "" && res.ExecutionBlocked == "" && res.Findings == 0 && (!res.Done || res.Exit != 0) {
			// The step said not done because of checks the comparison has now
			// accounted for. Its rule is the gate's, and the gate is satisfied.
			res.Done, res.Exit = true, 0
			res.Output = sayBaseCleared + "\n" + res.Output
		}
		if checksVerification(job.Stage) {
			if reason := verificationReason(res); reason != "" {
				// A missing final assessment must not hide concrete failing evidence.
				// The legacy guard cannot safely reclassify assertion failures as machinery.
				if _, failed := terminalCheckFailure(notes, spec.BaselineCommit); res.ExecutionBlocked == "report_incomplete" && failed {
					res.ExecutionBlocked = ""
				}
				if res.ExecutionBlocked == "" && !res.JobBudgetStopped {
					res.VerificationFailureKey = failureKey
				}
				res.Done = false
				if res.Repair != nil && res.Repair.Decision == "fixed" {
					repair := *res.Repair
					repair.Decision = "needs_repair"
					repair.Reason = "Required verification is incomplete: " + reason
					res.Repair = &repair
				}
				res.Exit = 1
				res.Output = "Verification blocked: " + reason + ". The completion guard only reads saved results; it does not run tests. Reuse current passing evidence; rerun only unresolved scope after the repair, or report what remains blocked.\n" + res.Output
			} else if res.Done && spec.BaselineCommit != "" {
				note := verification.BaselineNotePrefix + spec.BaselineCommit + "."
				if slices.Contains(notes, note) {
					res.Output = note + "\n" + res.Output
				}
			}
		}
		if tests != nil {
			res.Tests = tests
			if named, ok := conv.(testCaseReporter); ok {
				res.Cases = named.TestCases()
			}
		}
	}
	res = measuredTestEvidence(res)
	res.Chat = conv.ID()
	if s, ok := conv.(spender); ok {
		res.Spent = s.Spent()
		if live, ok := conv.(interface{ SpendRecorded() bool }); ok {
			res.SpendRecorded = live.SpendRecorded()
		}
		if !res.SpendRecorded && job.Item.Stream != nil {
			// Open starts a new spending segment, even when it reopens the same
			// transcript. Add its saved round base once here; report replay only
			// sees the resulting cumulative receipt, including after a restart.
			for _, ph := range job.Item.Stream.Phases {
				if ph.Name == job.Stage.Name {
					res.Spent += ph.RoundCosts[max(1, job.Round)]
					break
				}
			}
		}
	}
	if m, ok := conv.(modeler); ok {
		res.Model = m.Model()
		if identity, ok := conv.(interface{ LastModel() string }); ok {
			if last := identity.LastModel(); last != "" {
				res.Model = last
			}
		}
	}
	return res, nil
}

// itemTeam is the item's team id, "" when it has none yet.
func itemTeam(it factory.Item) string {
	if it.Stream == nil {
		return ""
	}
	return strings.TrimSpace(it.Stream.Room)
}

// stageChatName is the conversation's name: the item's ref and the stage's,
// with the round over the rounds when there may be more than one.
func stageChatName(job Job) string {
	name := job.Item.Ref() + " · " + stageLabel(job.Stage)
	if job.Stage.Max > 1 {
		round := job.Round
		if round < 1 {
			round = 1
		}
		name += " " + strconv.Itoa(round) + "/" + strconv.Itoa(job.Stage.Max)
	}
	return name
}

// stageHandle is the stage conversation's address in the item's team: the
// stage's name, lowercase, with the round after it from round 2 on (`review2`),
// cut to fit a handle. "" when the name cannot be one.
//
// A STAGE IS CALLED WHAT IT IS, FOR GOOD. A member with no given handle is
// renamed by its title model, and the team then hears `@plan is now @dispute`
// and so does the stage, in the middle of a plan the person reads as `plan`
// (2026-10-18). A given handle is never chosen again (internal/teams).
func stageHandle(job Job) string {
	var b strings.Builder
	for _, r := range strings.ToLower(stageLabel(job.Stage)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	name, round := b.String(), ""
	if job.Round > 1 {
		round = strconv.Itoa(job.Round)
	}
	if most := stageHandleMost - len(round); len(name) > most {
		name = name[:max(most, 0)]
	}
	if len(name) < 2 {
		return ""
	}
	return name + round
}

// stageHandleMost is the longest a team handle may be (internal/teams'
// HandleWordMax, the limit for handles the engine picks), spelled here so
// this package does not import the teams store.
const stageHandleMost = 12

// stageAsk is the brief's first line, the stage's name and its ask: `review:
// read it as a stranger would`. A reminder says it again (stagereport.go).
func stageAsk(job Job) string {
	ask := stageLabel(job.Stage)
	if f := job.Item.FollowUp; f != nil && f.Kind == "readiness" && factory.IsCIRepairStage(job.Stage) {
		if job.Item.PullRequest != nil && !job.Item.PullRequest.Draft {
			return ask + ": perform a read-only check of the changed PR head, complete diff, description and feedback before returning to monitoring. Do not edit, push, change draft status, or require a human approving review."
		}
		return ask + ": perform the final read-only code, description and feedback check before the service marks this draft Ready for Review. Do not edit code or require a human approving review."
	}
	if a := oneLine(job.Stage.Ask); a != "" {
		ask += ": " + a
	}
	return ask
}

// stageLabel is a stage's name, or its ask's first words when it has none.
func stageLabel(s factory.Stage) string {
	if name := oneLine(s.Name); name != "" {
		return name
	}
	return factory.ParseStage(s.Ask).Name
}

// stageBrief is the conversation's opening, in the order a step needs it:
//
//  1. the job: the ask in one line, the step's role, its place among the
//     stages, and a task's own words;
//  2. the situation: the item (brief.go: its facts, files, checks, comments
//     and work tree), the read before work, the notes, attached context, what
//     the steps before it handed on (handover.go) and, from round 2, what the
//     last round left;
//  3. how to work: the shipped method, the plan's own instruction, how checks
//     are run, the rules, the scratch folder, where questions go;
//  4. what done looks like: how the step is judged, then the evidence rules
//     and report shape, where they bind, right before the closing that asks
//     for the report.
//
// EVERY PART IS LEFT OUT WHEN THERE IS NOTHING TO SAY (the emptiness law),
// except the ask and the closing, which every stage has.
//
// THE EVIDENCE RULES SIT WITH THE REPORT. Until 2026-12 they came after the
// questions paragraph as the brief's twentieth paragraph, far from the method
// that runs the checks and the knobs that judge them; a step read them, if at
// all, after it had already decided what to report.
func stageBrief(job Job) string {
	var b strings.Builder
	para := func(lines ...string) {
		var kept []string
		for _, l := range lines {
			if l = strings.TrimRight(l, " \n"); l != "" {
				kept = append(kept, l)
			}
		}
		if len(kept) == 0 {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(strings.Join(kept, "\n"))
	}
	// 1 · the job
	para(stageAsk(job))
	para(stageRole(job))
	para(stagePlace(job))
	para(taskBrief(job))
	// 2 · the situation
	for _, p := range itemContext(job) {
		para(p...)
	}
	para(firstReadBrief(job))
	// EACH NOTE ONCE, where it first appeared. Every round's notes are kept
	// for the steps after it, so a receipt three rounds repeated was listed
	// three times: job 13's third Proof brief carried 24 notes, 8 of them
	// repeats, in 9,600 characters.
	var notes []string
	seen := map[string]bool{}
	for _, n := range job.Notes {
		if n = oneLine(n); n != "" && !seen[n] {
			seen[n] = true
			notes = append(notes, "- "+n)
		}
	}
	if len(notes) > 0 {
		para(append([]string{"notes:"}, notes...)...)
	}
	para(jobContextBrief(job))
	for _, p := range handover(job) {
		para(p...)
	}
	para(fixThenCheck(job))
	// 3 · how to work
	para(stageMethodBrief(job))
	para(planBrief(job))
	para(stageChecks(job))
	para(rulesBrief(job))
	para(scratchBrief(ScratchDir(job.Dir)))
	para(briefAsk)
	// 4 · what done looks like, the evidence it is shown with, and the report
	para(stageDone(job))
	para(briefEvidence)
	if factory.IsProofStage(job.Stage) || factory.IsCIRepairStage(job.Stage) {
		para(briefPublishSummary)
	}
	if factory.IsProofStage(job.Stage) {
		para(briefLimitations)
	}
	para(briefNoTeamPost + " " + briefClosing)

	return b.String()
}

// briefEvidence is how a step shows what it did: the report's shape and the
// rules its evidence is held to.
const briefEvidence = "Write the handover later steps and the person read in stage_result's output field, not only in claims: what changed, each command you ran with its actual result, what was not run and why, and what remains open. Evidence rules: report a check as run only when its tool output shows execution; label refusals and skipped commands as unrun. Label inspection as inspection. Preserve real command exits, including through pipes; a printed exit marker is not a receipt. Numeric totals come from command receipts."

// briefDoneTrue is what `done` means in the report: the ask carried out, not
// the round over. A check the step could not run leaves the ask open.
const briefDoneTrue = "done is true only when the ask is carried out; a required check that did not run or pass leaves it open."

// briefLimitations is how Proof says what it could not check here without a
// claim that stops the job ([factory.LimitationPrefix]). Only Proof is told:
// the other briefs are at their byte budgets.
var briefLimitations = "For what you could not check here that is not a claim, add a note starting " + strconv.Quote(factory.LimitationPrefix) + " and why; the pull request lists it and it does not stop the job. A claim you could not show stays a claim."

// briefPublishSummary is the proof and CI-repair steps' extra report field.
const briefPublishSummary = "Supply publish_summary: up to three complete PR-ready bullets describing the final implementation including review fixes, with accurate names and no personal names."

// stageDone is what finishing means for this step: its knobs in words, then
// how a judged step is judged.
func stageDone(job Job) string {
	line := "how this step finishes: " + stageKnobs(job)
	if says := untilSays(job); says != "" {
		line += "\n" + says
	}
	return line + "\n" + briefDoneTrue
}

// stageMethodYields follows the method when the step's ask is not the shipped
// one (a person's edit or a pipeline file's own words), so those words, not the
// shipped method, settle any difference.
const stageMethodYields = "This step's ask is not the shipped one: where the ask above and this method differ, the ask wins."

// stageMethodBrief is the shipped step's method, with [stageMethodYields]
// after it when the ask is not the shipped one. "" for a custom step.
func stageMethodBrief(job Job) string {
	method := factory.StageMethod(job.Stage)
	if method == "" {
		return ""
	}
	ask := oneLine(job.Stage.Ask)
	if shipped, ok := factory.ShippedStage(job.Stage.Name); ok && ask != "" && oneLine(shipped.Ask) != ask {
		return method + "\n" + stageMethodYields
	}
	return method
}

// fixThenCheck is the paragraph that opens every round after the first with
// what the round before it reported, and what to do with it:
//
//	round 2 of review. The last round reported:
//	the refund is counted twice in Export
//	1 finding still open
//	not shown: refunds count once
//	Use current passing evidence. Correct the unresolved check or changed code, then review only the affected behaviour and report what remains open.
//
// A stage that runs until done is told it did not finish and to carry on from
// what is in the checkout instead. "" on round 1 and when nothing came back.
//
// A ROUND THAT ONLY LOOKS AGAIN FINDS THE SAME THING AGAIN. On the 2026-10-08
// hand run review found one finding, the person said one more round, and round
// 2 reviewed the same unchanged tree and found it again; until clean never
// converged, because no round was ever asked to change anything.
//
// EVERY ROUND IS A FRESH CONVERSATION, SO THIS IS ALL IT KNOWS OF THE LAST.
// Until 2026-10-20 only a stage with a verification condition was told,
// and only the first line of what it said: a plan or a write that went round
// again started from nothing, and a review lost the findings it had listed.
func fixThenCheck(job Job) string {
	if job.Round < 2 || job.Last == nil {
		return ""
	}
	name := stageLabel(job.Stage)
	head := "round " + strconv.Itoa(job.Round) + " of " + name + "."
	if found := lastFound(*job.Last); found != "" {
		head += " The last round reported:\n" + found
	}
	if f := job.Item.FollowUp; f != nil && f.Kind == "readiness" && factory.IsCIRepairStage(job.Stage) {
		return head + "\nCorrect the specific execution or reporting problem and finish the same read-only final check. Report needs_repair for an actual code finding; do not invent edits or repeat unrelated tests."
	}
	switch strings.TrimSpace(job.Stage.Until) {
	case factory.UntilClean, factory.UntilGreen, factory.UntilProven, factory.UntilNoNewFailures:
		return head + "\nUse current passing evidence. Correct the unresolved check or changed code, then " + name + " only the affected behaviour and report what remains open."
	}
	return head + "\nIt did not finish. Carry on from what it left in the checkout, and report done once the ask is carried out."
}

// untilSays is the sentence a stage judged on what it leaves reads about how
// it is judged: what findings count for one that runs until clean, what a
// claim needs for one that runs until proven, "" for any other stage. IT IS
// SAID HERE, ONCE PER STEP, NOT IN `stage_result`'s DESCRIPTION, which every
// call of every stage pays for.
//
// A REVIEW THAT FIXED WHAT IT FOUND IS CLEAN. Until 2026-10-20 nothing said
// whether findings counted what a round found or what it left, and a reviewer
// that found three problems, fixed them, and honestly reported three failed.
// A proof claim with blank evidence was never proven, and nothing said so.
func untilSays(job Job) string {
	switch strings.TrimSpace(job.Stage.Until) {
	case factory.UntilClean:
		return "findings counts only what is still wrong once this round's own fixes are in: a problem you found and fixed is not a finding, and " + stageLabel(job.Stage) + " is clean at zero."
	case factory.UntilProven:
		return "every claim needs its evidence, what shows it (the command and its result, the file, the screenshot): a claim with none is not proven. " +
			"A claim shown by a screenshot, log or recording lists that file in its files."
	}
	return ""
}

// lastFound is a round's report as the next round reads it, one part to a
// line: what it said, how many findings it left open, and each claim it could
// not show with its evidence. It is cut to [briefLastMost] characters and
// marked where it was cut. ITS NOTES ARE NOT REPEATED HERE: every round's notes
// are folded into the job's ([floorLoop.fold]) and open the brief already.
func lastFound(r factory.StageResult) string {
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(r.Output), "\n") {
		if l = oneLine(l); l != "" {
			lines = append(lines, l)
		}
	}
	if r.Findings > 0 {
		lines = append(lines, plural(r.Findings, "finding")+" still open")
	}
	for _, cl := range r.Claims {
		if cl.OK {
			continue
		}
		if t := oneLine(cl.Text); t != "" {
			if ev := oneLine(cl.Evidence); ev != "" {
				t += " (" + ev + ")"
			}
			lines = append(lines, "not shown: "+t)
		}
	}
	found := strings.Join(lines, "\n")
	if r := []rune(found); len(r) > briefLastMost {
		found = strings.TrimSpace(string(r[:briefLastMost])) + " …"
	}
	return found
}

// stagePlace is the run's stages in order and which one this is, with the
// sentence that keeps a stage to its own part: `stages: plan › write › test ›
// review › proof · this is plan: do this stage's part, and leave the rest to
// the stages after it`. "" when the item carries no phases to name.
//
// A STAGE THAT DOES NOT KNOW IT IS ONE OF SEVERAL DOES ALL OF THEM. On the
// 2026-10-08 run on factory-demo, plan's brief said only `plan: read the
// issue and say how`, and the conversation (unattended, at the allow posture,
// told its work is judged on being done) wrote the fix and its test before
// write had started. The order is read off the item's phases, which are the
// stages that fit this item, so a skipped stage is not named.
func stagePlace(job Job) string {
	if job.Item.Stream == nil || len(job.Item.Stream.Phases) < 2 {
		return ""
	}
	names := make([]string, 0, len(job.Item.Stream.Phases))
	for _, ph := range job.Item.Stream.Phases {
		if n := oneLine(ph.Name); n != "" {
			names = append(names, n)
		}
	}
	me := stageLabel(job.Stage)
	if len(names) < 2 || me == "" {
		return ""
	}
	line := "stages: " + strings.Join(names, " › ") + " · this is " + me
	if names[len(names)-1] == me {
		return line + ", the last: do this stage's part"
	}
	return line + ": do this stage's part, and leave the rest to the stages after it"
}

// cutBody is the item's body, at most [briefBodyMost] characters, cut at a
// rune and marked when cut.
func cutBody(body string) string { return cutAt(body, briefBodyMost) }

// resultWords is one result's head in a row: done or incomplete, then only
// the counts that are not zero, `done · 2 findings · 3 claims · exit 1`. What
// it said and what it claimed are carried under it (handover.go).
func resultWords(r factory.StageResult) string {
	parts := []string{"incomplete"}
	if r.Done {
		parts[0] = "done"
	}
	if r.Findings > 0 {
		parts = append(parts, plural(r.Findings, "finding"))
	}
	if len(r.Claims) > 0 {
		parts = append(parts, plural(len(r.Claims), "claim"))
	}
	if r.Exit != 0 {
		parts = append(parts, "exit "+strconv.Itoa(r.Exit))
	}
	return strings.Join(parts, " · ")
}

// stageKnobs is the stage's structure in words: `until clean · max 2 · fanout
// per-finding · thinking strong`, with `round 2` once it has looped.
func stageKnobs(job Job) string {
	s := job.Stage
	until := strings.TrimSpace(s.Until)
	if until == "" {
		until = factory.UntilDone
	}
	parts := []string{"until " + until}
	if s.Max > 1 {
		parts = append(parts, "max "+strconv.Itoa(s.Max))
	}
	if f := oneLine(s.Fanout); f != "" && f != "one" {
		parts = append(parts, "fanout "+f)
	}
	if e := oneLine(s.Effort); e != "" {
		parts = append(parts, "thinking "+e)
	}
	if job.Round > 1 {
		parts = append(parts, "round "+strconv.Itoa(job.Round))
	}
	return strings.Join(parts, " · ")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// firstLine is the first non-empty line of s, at most 120 characters.
func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = oneLine(l); l != "" {
			if r := []rune(l); len(r) > 120 {
				return strings.TrimSpace(string(r[:120])) + " …"
			}
			return l
		}
	}
	return ""
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// stageDoor is the door one round hands its conversation. It keeps the last
// report, how many there were, and every proposal, merged in the order they
// came.
type stageDoor struct {
	mu      sync.Mutex
	report  *factory.StageResult
	reports int
	edit    factory.PlanEdit
	edited  bool
	// stage is the step the round runs, whose until a report is checked
	// against before it is held ([factory.ReportFault]). The zero stage runs
	// until done, which no report contradicts.
	stage         factory.Stage
	readinessHead string
	feedbackHead  string
	// ask is the round's road to the manager (Job.Ask), nil for none.
	ask func(ctx context.Context, q factory.Asked) (string, error)
	// areas are the step's own folders, its checkout first, that a claim's
	// files are read from; keep keeps their bytes with the job (Job.KeepClaimFile).
	areas []string
	keep  func(id string, data []byte) error
}

// errNobodyToAsk is a question from a round that has no road to the manager.
var errNobodyToAsk = errors.New("this stage has nobody to ask")

// Ask puts the stage's question to the item's manager and answers its
// answer, or the person's when the manager sent it on (inbox.go). It waits
// until there is one, or ctx ends.
func (d *stageDoor) Ask(ctx context.Context, q factory.Asked) (string, error) {
	if d.ask == nil {
		return "", errNobodyToAsk
	}
	return d.ask(ctx, q)
}

func newStageDoor() *stageDoor { return &stageDoor{} }

// Report keeps the round's result. EVERY REPORT IS TAKEN AND THE LAST ONE
// STANDS: a careful step reports `done: false, the test fails`, fixes the
// test, and says so again, and until 2026-10-20 its first report was final and
// a correct step was judged a failed one.
//
// THIS IS THE ONE PLACE A REPORT IS ACCEPTED. An error returned here reaches
// the model as `not reported: <why>` in the same turn (internal/session's
// tools_stage.go) and any completion held before it is withdrawn, so a check of a
// report against its step's rule belongs here and nowhere else: the step puts
// it right and calls again.
//
// A REPORT THAT CONTRADICTS ITS STEP'S RULE IS NOT HELD. A review that says
// done with findings still open, or a proof claim marked ok with nothing
// showing it, is answered with the fix ([factory.ReportFault], the judge's own
// rules) and withdraws an earlier completion. Until 2026-10-20 such a report was
// held and failed by the judge after the round, so a whole round was spent to
// learn what the call itself gave away. An honest shortfall, done: false or a
// claim marked ok: false, is held like any report and judged into another
// round. A refused call is not counted in Reports: nothing was reported.
func (d *stageDoor) Report(_ context.Context, result factory.StageResult) error {
	head := d.readinessHead
	if head == "" && result.Repair != nil && result.Repair.Decision == "no_change" {
		head = d.feedbackHead
	}
	if !result.Checkpoint && head != "" && result.Done && (result.Repair == nil || (result.Repair.Decision != "needs_repair" && result.Repair.Decision != "needs_you")) {
		if why := factory.ReadinessReportFault(head, result); why != "" {
			d.RejectReport()
			return errors.New(why)
		}
	}
	if why := factory.ReportFault(d.stage, result); !result.Checkpoint && why != "" {
		d.RejectReport()
		return errors.New(why)
	}
	r := result
	r.Claims = append([]factory.Claim(nil), result.Claims...)
	if err := d.keepClaimFiles(r.Claims); err != nil {
		d.RejectReport()
		return err
	}
	for i := range r.Claims {
		// ONLY THE FACTORY CARRIES A CLAIM AS ACCEPTED ([factory.CarryAccepted]).
		if r.Claims[i].Medium == factory.MediumAccepted {
			r.Claims[i].Medium = ""
		}
		r.Claims[i].Carried = factory.CarriedAcceptance{}
	}
	// THE FACTORY'S LINES ARE THE FACTORY'S: an accepted shortfall, a guard's
	// unresolved check and a check receipt are written after the round from
	// what was measured, never taken from the step's own notes.
	r.Notes = nil
	for _, n := range result.Notes {
		if !factory.ReservedNote(n) {
			r.Notes = append(r.Notes, n)
		}
	}
	r.Reports, r.Inferred, r.UnchangedWriteBase = 0, false, ""
	d.mu.Lock()
	defer d.mu.Unlock()
	d.report = &r
	d.reports++
	return nil
}

// keepClaimFiles reads every file the claims name from the step's own
// folders and keeps its bytes with the job, describing each in place. A
// file that cannot be handed over refuses the whole report, before any byte
// is kept, with what to put right.
func (d *stageDoor) keepClaimFiles(claims []factory.Claim) error {
	type read struct {
		claim, file int
		described   factory.ClaimFile
		data        []byte
	}
	var reads []read
	for i, c := range claims {
		if len(c.Files) == 0 {
			continue
		}
		if len(c.Files) > factory.ClaimFilesMost {
			return fmt.Errorf("the claim %q names %d files; a claim carries at most %d files", c.Text, len(c.Files), factory.ClaimFilesMost)
		}
		if d.keep == nil {
			return errors.New("this runner keeps no files for claims; leave out files and say in evidence where the file is")
		}
		for j, f := range c.Files {
			described, data, err := factory.ReadClaimFile(d.areas, f.Source)
			if err != nil {
				return err
			}
			reads = append(reads, read{i, j, described, data})
		}
	}
	for _, r := range reads {
		if err := d.keep(r.described.ID, r.data); err != nil {
			return fmt.Errorf("%s could not be kept with the job: %v", r.described.Name, err)
		}
	}
	for i := range claims {
		// A copy, so the step's own slice is never written through.
		claims[i].Files = slices.Clone(claims[i].Files)
	}
	for _, r := range reads {
		claims[r.claim].Files[r.file] = r.described
	}
	return nil
}

// Edit keeps a proposal. Nothing is applied here: the loop applies the
// round's edit through [factory.Adapt] after the round.
func (d *stageDoor) Edit(_ context.Context, edit factory.PlanEdit) error {
	if edit.Empty() {
		return errors.New("the proposal changes nothing")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.edit.Add = append(d.edit.Add, edit.Add...)
	d.edit.On = append(d.edit.On, edit.On...)
	d.edit.Skip = append(d.edit.Skip, edit.Skip...)
	d.edit.Remove = append(d.edit.Remove, edit.Remove...)
	d.edit.Move = append(d.edit.Move, edit.Move...)
	if why := strings.TrimSpace(edit.Why); why != "" {
		d.edit.Why = why
	}
	d.edited = true
	return nil
}

// result is the last report and how many there were, or a zero result when
// there was none, with the round's merged proposal on it either way.
func (d *stageDoor) result() factory.StageResult {
	d.mu.Lock()
	defer d.mu.Unlock()
	var r factory.StageResult
	if d.report != nil {
		r = *d.report
		r.Reports = d.reports
	}
	if d.edited {
		e := d.edit
		r.Edit = &e
	}
	return r
}

// RejectReport withdraws a previous completion when a newer attempt is refused.
// Keep its evidence for correction, but never let stale success stand in for it.
// ONLY A DONE REPORT IS WITHDRAWN: an incomplete one (a blocker, a "needs you")
// is not a success, and turning it into a checkpoint would hide what it said.
func (d *stageDoor) RejectReport() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.report != nil && d.report.Done {
		d.report.Checkpoint = true
	}
}

// invalidateCompletion keeps progress while withdrawing a superseded terminal report.
func (d *stageDoor) invalidateCompletion(priorReports int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.report != nil && d.reports == priorReports {
		d.report.Checkpoint = true
	}
}

// empty says no report arrived.
func (d *stageDoor) empty() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.report == nil
}

// ── the fake maker ─────────────────────────────────────────────────────────

// FakeMaker opens [FakeConversation]s for tests, here and in the loop's. Each
// conversation runs Script in its own goroutine as the model would, and its
// turn ends when Script returns. A nil Script is a conversation that stops at
// once without reporting.
type FakeMaker struct {
	Script func(ctx context.Context, c *FakeConversation)
	// FollowUp is the turn words sent after the script's turn ended start, as
	// a conversation starts a next turn on a message that arrives while it is
	// idle. Nil is a turn that ends at once without reporting.
	FollowUp func(ctx context.Context, c *FakeConversation, words string)
	// Infer, when set, is the report the factory makes for a conversation that
	// never reported, from the ask it is handed ([inferrer]). Nil is a
	// conversation that cannot make one.
	Infer func(ctx context.Context, c *FakeConversation, ask string) (factory.StageResult, error)
	// Fail, when set, is what Open answers instead of a conversation.
	Fail error

	mu    sync.Mutex
	convs []*FakeConversation
}

// Open starts one fake conversation.
func (m *FakeMaker) Open(ctx context.Context, spec ConversationSpec) (Conversation, error) {
	if m.Fail != nil {
		return nil, m.Fail
	}
	m.mu.Lock()
	c := &FakeConversation{
		Spec:     spec,
		maker:    m,
		id:       fakeID(spec, len(m.convs)+1),
		heard:    make(chan string, 16),
		captions: make(chan string, 64),
		done:     make(chan struct{}),
		closed:   make(chan struct{}),
	}
	m.convs = append(m.convs, c)
	m.mu.Unlock()
	turn, cancel := context.WithCancel(ctx)
	c.turn = turn
	go func() {
		<-c.closed
		cancel()
	}()
	done := c.done
	go func() {
		defer close(done)
		if m.Script != nil {
			m.Script(turn, c)
		}
	}()
	if m.Infer != nil {
		return inferringFake{c}, nil
	}
	return c, nil
}

// inferringFake is a [FakeConversation] that can make its step's report,
// which a fake opened by a maker with Infer is.
type inferringFake struct{ *FakeConversation }

// Infer keeps the ask and answers the maker's Infer.
func (f inferringFake) Infer(ctx context.Context, ask string) (factory.StageResult, error) {
	f.keepInferred(ask)
	return f.maker.Infer(ctx, f.FakeConversation, ask)
}

func (c *FakeConversation) keepInferred(ask string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inferred = append(c.inferred, ask)
}

// Opened is every conversation opened so far, in order.
func (m *FakeMaker) Opened() []*FakeConversation {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*FakeConversation(nil), m.convs...)
}

// FakeConversation is one conversation [FakeMaker] opened.
type FakeConversation struct {
	Spec ConversationSpec

	maker    *FakeMaker
	turn     context.Context
	id       string
	heard    chan string
	captions chan string
	done     chan struct{}
	closed   chan struct{}

	mu       sync.Mutex
	sent     []string
	noted    []string
	model    string
	isClosed bool
	// required is the tool the current turn must call, "" for none;
	// failure is what its Wait answers; last is what the model last said;
	// inferred is every ask the factory's own report was made from.
	required string
	failure  error
	last     string
	inferred []string
}

// Model is the model the fake is on: the spec's, then the last SetModel.
func (c *FakeConversation) Model() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.model == "" {
		return c.Spec.Model
	}
	return c.model
}

// SetModel switches the fake's model, as a person's pick does.
func (c *FakeConversation) SetModel(model string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.model = model
}

// Send records the words and hands them to the script through Heard while
// its turn runs, or starts the maker's FollowUp turn on them when it has ended.
func (c *FakeConversation) Send(_ context.Context, words string) error {
	return c.deliver(words, false, "")
}

// Note is Send for codeaf's own words, kept apart in Noted.
func (c *FakeConversation) Note(_ context.Context, words string) error {
	return c.deliver(words, true, "")
}

// NoteRequiring is Note for a turn that must call tool first ([requirer]); the
// FollowUp turn reads it with Required, as a model reads `tool_choice`.
func (c *FakeConversation) NoteRequiring(_ context.Context, words, tool string) error {
	return c.deliver(words, true, tool)
}

func (c *FakeConversation) deliver(words string, note bool, required string) error {
	c.mu.Lock()
	if note {
		c.noted = append(c.noted, words)
	} else {
		c.sent = append(c.sent, words)
	}
	idle := false
	select {
	case <-c.done:
		idle = true
	default:
	}
	if !idle {
		c.mu.Unlock()
		select {
		case c.heard <- words:
		default:
		}
		return nil
	}
	done := make(chan struct{})
	c.done, c.required, c.failure = done, required, nil
	c.mu.Unlock()
	go func() {
		defer close(done)
		if f := c.maker.FollowUp; f != nil {
			f(c.turn, c, words)
		}
	}()
	return nil
}

// Wait returns when the current turn does, with what Fail said of it, or
// when ctx ends.
func (c *FakeConversation) Wait(ctx context.Context) error {
	c.mu.Lock()
	done := c.done
	c.mu.Unlock()
	select {
	case <-done:
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.failure
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Fail ends the script's current turn with err, as a provider's refusal or a
// spending limit ends a real one; the next turn starts clean.
func (c *FakeConversation) Fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.failure = err
}

// Required is the tool the current turn must call, "" for none.
func (c *FakeConversation) Required() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.required
}

// Answer is the script saying words, which LastWords then answers.
func (c *FakeConversation) Answer(words string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last = words
}

// LastWords is what the script last said with Answer.
func (c *FakeConversation) LastWords() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// Inferred is every ask the factory's own report was made from, in order.
func (c *FakeConversation) Inferred() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.inferred...)
}

// Captions is what Say sends.
func (c *FakeConversation) Captions(context.Context) <-chan string { return c.captions }

// ID is `fake-1`, `fake-2`, … in the order they were opened.
func (c *FakeConversation) ID() string { return c.id }

// Close ends the script's context; a second Close does nothing.
func (c *FakeConversation) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.isClosed {
		c.isClosed = true
		close(c.closed)
	}
}

// Closed says whether the executor closed it.
func (c *FakeConversation) Closed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.isClosed
}

// Sent is every word the executor forwarded, in order.
func (c *FakeConversation) Sent() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.sent...)
}

// Noted is every note codeaf itself sent, in order.
func (c *FakeConversation) Noted() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.noted...)
}

// Heard is the script's side of Send.
func (c *FakeConversation) Heard() <-chan string { return c.heard }

// Say puts one caption on the conversation's running account.
func (c *FakeConversation) Say(line string) { c.captions <- line }

// fakeID is a fake conversation's id: the one it reopens, else a new number.
func fakeID(spec ConversationSpec, n int) string {
	if spec.Resume != "" {
		return spec.Resume
	}
	return fmt.Sprintf("fake-%d", n)
}

// A concrete rejection survives the round's summary and next retry. It must
// never be reduced to "no result" when the model did report a result that the
// factory could not verify.
func verificationReason(res factory.StageResult) string {
	var reasons []string
	for _, note := range res.Notes {
		if strings.HasPrefix(note, verification.FailurePrefix) {
			reasons = append(reasons, strings.TrimSpace(strings.TrimPrefix(note, verification.FailurePrefix)))
		}
	}
	return strings.Join(reasons, "; ")
}

// baseMeasurer is a conversation whose maker can compare its failing checks
// with the job's base by running them (cmd/codeaf's stageConversation). It
// answers how many failing checks the comparison cleared.
type baseMeasurer interface {
	MeasureBase(ctx context.Context, base string) (int, error)
}

// sayBaseCleared opens the report of a step the factory's comparison passed.
const sayBaseCleared = "The factory ran the failing tests on the base commit too: every failure is already there, so none is new."

// notesBlock says whether these execution notes hold a verification failure.
func notesBlock(notes []string) bool {
	for _, n := range notes {
		if strings.HasPrefix(n, verification.FailurePrefix) {
			return true
		}
	}
	return false
}

// terminalCheckFailure reads only current measured check receipts, after Wait
// has established quiescence. A missing exit, presentation failure or prose is
// not an assertion failure and still gets bounded report recovery.
func terminalCheckFailure(notes []string, baselineCommit string) (int, bool) {
	for _, note := range notes {
		raw, ok := strings.CutPrefix(note, factory.CheckReceiptPrefix)
		if !ok {
			continue
		}
		var check struct {
			Exit          *int   `json:"exit"`
			Outcome       string `json:"outcome"`
			BaseCommit    string `json:"base_commit"`
			BaseReceiptID string `json:"base_receipt_id"`
			Accepted      bool   `json:"accepted"`
		}
		if json.Unmarshal([]byte(raw), &check) == nil && check.Exit != nil && *check.Exit != 0 && check.Outcome == "failed" {
			if check.Accepted {
				continue
			}
			if baselineCommit != "" && check.BaseCommit == baselineCommit && check.BaseReceiptID != "" {
				continue
			}
			return *check.Exit, true
		}
	}
	return 0, false
}

// A bounded correction stays in the existing conversation with its execution
// history. The job's live budget and the stage wall still govern every turn.
const stageVerificationCorrections = 2

type executionReporter interface {
	ExecutionNotes() ([]string, *factory.TestCounts)
}

// testCaseReporter names the tests behind the counts the conversation's
// latest execution evidence reported ([factory.TestCase]).
type testCaseReporter interface {
	TestCases() []factory.TestCase
}

func checksVerification(st factory.Stage) bool {
	return strings.EqualFold(st.Name, "proof") || strings.EqualFold(st.Name, "test") || st.Until == factory.UntilGreen || st.Until == factory.UntilProven || st.Until == factory.UntilNoNewFailures || factory.IsCIRepairStage(st)
}

// New owners provide strict, checkout-bound repair evidence. Existing adapters
// keep their old execution contract; no fabricated receipts fill a missing door.
func reportExecutionNotes(owner executionReporter, r factory.StageResult) ([]string, *factory.TestCounts, string) {
	if r.Repair != nil && r.Repair.Decision == "fixed" {
		if strict, ok := owner.(interface {
			RepairExecutionNotes() ([]string, *factory.TestCounts)
		}); ok {
			notes, tests := strict.RepairExecutionNotes()
			return notes, tests, ""
		}
	}
	if observed, ok := owner.(interface {
		VerificationEvidence() ([]string, *factory.TestCounts, string)
	}); ok {
		return observed.VerificationEvidence()
	}
	notes, tests := owner.ExecutionNotes()
	return notes, tests, ""
}

// Reopening restores the stage's purpose and completion ownership as well as
// its transcript. In particular a Plan resumes planning, not implementation or
// proof, and a saved decision rides beside the existing draft rather than
// asking the worker to rediscover it.
func resumedStageBrief(job Job) string {
	role := stageRole(job)
	if checks := stageChecks(job); checks != "" {
		role += "\n\n" + checks
	}
	return stageAsk(job) + "\n\n" + role + "\n\n" + planBrief(job) + "\n\n" + carryOnBrief(job.CarryOn) + ciFollowUpBrief(job) + followProgressBrief(job)
}
