package run

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
	"github.com/Agent-Field/codeaf/internal/factory/publish"
)

// ApplyThreadModelQuote settles a paid reply without giving its lease
// authority over job steps. A repeated quote receipt cannot book twice.
func ApplyThreadModelQuote(it *factory.Item, settled *factory.JobModelQuote) error {
	spent, err := acceptModelQuote(it, settled)
	if err == nil {
		factory.AddChatSpend(it, spent)
	}
	return err
}

func acceptModelQuote(it *factory.Item, settled *factory.JobModelQuote) (float64, error) {
	q := it.ModelQuote
	if q == nil || settled == nil || q.ID != settled.ID {
		return 0, nil
	}
	if settled.ChargedUSD < 0 || math.IsNaN(settled.ChargedUSD) || math.IsInf(settled.ChargedUSD, 0) ||
		(settled.Hold != "" && settled.Hold != factory.QuoteHoldOverrun && settled.Hold != factory.QuoteHoldUnconfirmed) {
		return 0, fmt.Errorf("invalid model quote settlement")
	}
	updated := *q
	updated.ChargedUSD = max(q.ChargedUSD, settled.ChargedUSD)
	if q.Hold == "" || settled.Hold == factory.QuoteHoldOverrun {
		updated.Hold = settled.Hold
	}
	it.ModelQuote = &updated
	return updated.ChargedUSD - q.ChargedUSD, nil
}

// ApplyReport runs inside the store's existing Update path. The same fold,
// claim merge and bounded log writes serve both local rounds and HTTP reports.
func ApplyReport(it *factory.Item, report factory.RunReport, now time.Time) error {
	if it.Manual {
		return fmt.Errorf("automatic worker no longer owns this job; manual control is active")
	}
	if math.IsNaN(report.Cost) || math.IsInf(report.Cost, 0) || report.Cost < 0 {
		return fmt.Errorf("cost must be a finite nonnegative dollar amount")
	}
	// Resume may queue a paused job before its old lease has flushed the
	// cancelled round. That holder still owes the job its work and spending.
	if it.State == factory.StateNew && it.Stream != nil && !it.Stream.Ended.IsZero() {
		// Validate the whole report before preserving a sent request's receipt.
		raw, err := json.Marshal(it)
		if err != nil {
			return err
		}
		var candidate factory.Item
		if err := json.Unmarshal(raw, &candidate); err != nil {
			return err
		}
		candidate.State = factory.StateRunning
		if err := ApplyReport(&candidate, report, now); err != nil {
			return err
		}
		if report.PR == nil {
			// A publisher's already queued progress cannot revive a stopped job.
			if it.Stream != nil && candidate.Stream != nil {
				it.Stream.Spent = candidate.Stream.Spent
			}
			it.ModelQuote = candidate.ModelQuote
			return nil
		}
		if report.Publishing == nil || report.Publishing.State != "opened" {
			return fmt.Errorf("a stopped publisher reports an opened PR receipt")
		}
		candidate.Failure = nil
		if err := ShipPublished(&candidate, now); err != nil {
			return err
		}
		loopSay(&candidate, now, "said", stoppedPRWords(report.PR.URL))
		*it = candidate
		return nil
	}

	if it.State != factory.StateRunning && it.State != factory.StateNeedsYou && it.State != factory.StateQueued {
		return fmt.Errorf("job is no longer running")
	}
	if _, err := acceptModelQuote(it, report.ModelQuote); err != nil {
		return err
	}
	if report.PR != nil && report.CommentURL != "" {
		return fmt.Errorf("publish reports either a pr or a comment")
	}
	legacyReset := report.FollowUp != nil && it.FollowUp != nil && report.FollowUp.Attempt == 0 && it.FollowUp.Attempt > 0
	if legacyReset {
		f := *report.FollowUp
		f.Attempt = it.FollowUp.Attempt
		report.FollowUp = &f
	}
	previousPR := it.PullRequest
	if err := applyFollowObservation(it, report); err != nil {
		return err
	}
	completed := completedFollowReport(*it, report)
	if legacyReset && !completed {
		return fmt.Errorf("follow-up identity changed")
	}
	if completed && previousPR != nil && previousPR.HeadSHA == it.FollowUp.HeadSHA {
		// The service may have observed newer feedback while the worker was
		// checking this head. Completion cannot roll that observation backward.
		report.PR = nil
	}
	if report.Change != nil {
		if err := validateChange(report.Change); err != nil {
			return err
		}
		it.Change = report.Change
	}
	if report.ChangeBase != "" {
		it.ChangeBase = report.ChangeBase
	}
	if report.HeadCommit != "" {
		if !publish.ValidCommit(report.HeadCommit) {
			return fmt.Errorf("head_commit requires a full commit SHA")
		}
		it.HeadCommit = report.HeadCommit
	}
	if p := report.Publishing; p != nil {
		switch p.State {
		case "queued", "pushing", "opened", "failed":
		default:
			return fmt.Errorf("unknown publishing state")
		}
		if p.Attempt < 1 || (p.Code != "" && !publish.Known(p.Code)) {
			return fmt.Errorf("invalid publishing attempt or code")
		}
		if p.State == "failed" && p.Code == "" {
			return fmt.Errorf("failed publishing requires a code")
		}
		it.PublishStatus = p
		it.PublishError = ""
		if p.State == "failed" {
			it.PublishError = publish.Reason(p.Code, p.Detail)
		}
	}
	if report.FollowUp != nil {
		if it.FollowUp == nil || report.FollowUp.HeadSHA != it.FollowUp.HeadSHA || (report.FollowUp.Attempt != it.FollowUp.Attempt && !completed) {
			return fmt.Errorf("follow-up identity changed")
		}
		f := *it.FollowUp
		f.State, f.Reason, f.BlockedBy = report.FollowUp.State, report.FollowUp.Reason, report.FollowUp.BlockedBy
		if base := report.FollowUp.BaseSyncSHA; base != "" {
			if report.FollowUp.Kind != "pr" || !publish.ValidCommit(base) {
				return fmt.Errorf("invalid PR base update")
			}
			f.BaseSyncSHA = base
		}
		if f.Kind == "readiness" && report.FollowUp.Kind == "pr" && report.FollowUp.Readiness == nil {
			f.Kind = "pr"
			f.Readiness = nil
			f.Request = report.FollowUp.Request
		}

		if report.FollowUp.Readiness != nil {
			a := report.FollowUp.Readiness
			if a.State != "reviewing" && a.State != "reviewed" && a.State != "ready" && a.State != "checked" {
				return fmt.Errorf("unknown readiness state")
			}
			// ONLY THE MOVE TO READY NEEDS THE PUBLICATION THAT MAKES IT. A pull
			// request already marked ready keeps that record on its follow-up,
			// and every later Follow PR round reports the follow-up whole; a
			// report that only says again what the service holds was refused
			// here, so the first round after the pull request went ready lost
			// its results and the job stopped on "results not saved" with its
			// runner still holding it (found by the scenario tests, 2026-11-17).
			already := f.Readiness != nil && f.Readiness.State == "ready"
			if a.State == "ready" && !already && (f.Readiness == nil || f.Readiness.State != "reviewed" || !it.Publishing) {
				return fmt.Errorf("ready requires the recorded publication transition")
			}

			if f.Readiness == nil || a.Key != f.Readiness.Key || a.Head != f.Readiness.Head {
				return fmt.Errorf("readiness snapshot changed")
			}
			if (a.State == "reviewed" || a.State == "checked") && f.Readiness.State != a.State {
				if a.State == "checked" && (it.PullRequest == nil || it.PullRequest.Draft || it.PullRequest.HeadSHA != a.Head || !f.Readiness.External) {
					return fmt.Errorf("checked requires the captured external ready PR head")
				}
				found := false
				for _, step := range report.Stages {
					if step.Name == factory.FollowPRStep && step.Result != nil {
						if e := factory.ValidateReadinessReview(*it, *step.Result); e != nil {
							return e
						}
						found = true
					}
				}
				if !found && it.Stream != nil {
					for _, ph := range it.Stream.Phases {
						if ph.Name == factory.FollowPRStep && ph.Result != nil {
							if e := factory.ValidateReadinessReview(*it, *ph.Result); e != nil {
								return e
							}
							found = true
						}
					}
				}
				if !found {
					return fmt.Errorf("readiness requires the final review report")
				}
			}
			if f.Readiness.State != a.State && (a.State == "reviewed" || a.State == "ready") {
				word := "Final readiness review passed"
				if a.State == "ready" {
					word = "PR marked ready for review"
				}
				it.Note(now, word+" · head "+a.Head+" · "+a.Summary)
			}
			cp := *a
			cp.External = f.Readiness.External
			f.Readiness = &cp
		}
		it.FollowUp = &f
	}
	ensureStream(it, now)
	if report.AgentField != nil {
		it.AgentField = reportedAgentFieldRun(it, it.AgentField, *report.AgentField, now)
	}
	for name, r := range report.AgentFieldSteps {
		if r == nil {
			continue
		}
		if it.AgentFieldSteps == nil {
			it.AgentFieldSteps = map[string]*factory.AgentFieldRun{}
		}
		it.AgentFieldSteps[name] = reportedAgentFieldRun(it, it.AgentFieldSteps[name], *r, now)
	}
	if report.AgentField != nil || len(report.AgentFieldSteps) > 0 {
		SyncAgentFieldWait(it, now)
	}
	if err := reportRoom(it, report.Room); err != nil {
		return err
	}
	if report.Publish != "" {
		if report.Publish != "pr" && report.Publish != "comment" {
			return fmt.Errorf("publish must be pr or comment")
		}
		it.Publish = report.Publish
	}
	if report.CommentURL != "" {
		if strings.TrimSpace(report.CommentURL) == "" {
			return fmt.Errorf("comment requires a url")
		}
		it.CommentURL = report.CommentURL
		it.PullRequest = nil
	}
	if err := applyPipeline(it, report.Pipeline); err != nil {
		return err
	}
	for _, step := range report.Stages {
		if err := reportStep(it, step, now); err != nil {
			return err
		}
	}
	if completed {
		// Acknowledge only the revisions captured for this attempt. Feedback
		// arriving in flight remains pending; no worker-supplied map overwrites it.
		factory.AcknowledgeReview(it)
		it.FollowUp.Request = ""
		it.FollowUp.BaseSyncSHA = ""
		if it.QKind == "results_not_saved" {
			it.Question, it.QKind = "", ""
			it.Asking = nil
			it.Failure = nil
			it.State = factory.StateRunning
		}
	}
	addCost(it, report.Cost)
	applyModelUses(it, report.Models)
	for _, line := range report.Log {
		loopSay(it, now, line.Tone, line.Text)
	}
	mergeClaims(it, factory.WithoutUnheldCarries(*it, report.Claims))
	if err := reportQuestion(it, report.Question, report.QuestionKind, now); err != nil {
		return err
	}
	// THE HOLD IS THE SERVER'S OWN READING: a worker's runner records it on
	// its mirror, which a report does not carry, so the copy that decides Auto
	// works it out again from the plan and the rules it holds.
	it.RuleHold = PlanRuleHold(*it)
	if talk := strings.TrimSpace(report.Talk); talk != "" && strings.TrimSpace(it.Talk) == "" {
		it.Talk = talk
	}
	it.Notes = append(it.Notes, report.Notes...)
	if err := factory.MergeThread(it, report.Thread, report.Delivered); err != nil {
		return err
	}
	if err := reportPR(it, report.PR); err != nil {
		return err
	}
	return applyMerge(it, report.Merge, now)
}

// reportRoom records the item team the worker's factory stage opened, which
// only the worker's machine can know: its Stream.Room lives on the mirror, and
// without this the server's copy of the job never learns its team. THE ROOM IS
// WRITE-ONCE: a job that already has one keeps it, a different one is refused
// whole, and one that is not shaped like a team id is never recorded, so a
// worker cannot move a job into another team.
// ValidRoom validates the opaque logical crew id carried between a worker and its factory.
// It is an id, never a filesystem path. This does not establish local crew ownership.
func ValidRoom(room string) bool {
	return room != "" && len(room) <= 64 && strings.IndexFunc(room, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_')
	}) < 0
}

func reportRoom(it *factory.Item, room string) error {
	room = strings.TrimSpace(room)
	if room == "" {
		return nil
	}
	if !ValidRoom(room) {
		return fmt.Errorf("room is not a team id")
	}
	if have := strings.TrimSpace(it.Stream.Room); have != "" {
		if have != room {
			return fmt.Errorf("job already has a team")
		}
		return nil
	}
	it.Stream.Room = room
	return nil
}

// applyPipeline takes the shape of the worker's reshaped steps. The recipe
// bounded the reshaping on the worker; the one law kept here is the person's:
// an approve step on the job stays on, so no worker can skip a person's gate.
// A phase the job already has keeps the state the server holds for it.
func applyPipeline(it *factory.Item, change *factory.PipelineChange) error {
	if change == nil || len(change.Stages) == 0 {
		return nil
	}
	// A JOB AN AGENTFIELD REASONER RUNS has the run's calls for steps and no
	// approve gate of this factory's: what it was filed with is replaced.
	for _, st := range it.Stages {
		if strings.TrimSpace(it.RunOn) != "" {
			break
		}
		if !st.On || !factory.IsApprove(st) {
			continue
		}
		if i := factory.StageIndex(change.Stages, st.Name); i < 0 || !change.Stages[i].On {
			return fmt.Errorf("a worker cannot take an approve step off the pipeline")
		}
	}
	held := map[string]factory.Phase{}
	for _, ph := range it.Stream.Phases {
		held[ph.Name] = ph
	}
	phases := make([]factory.Phase, 0, len(change.Phases))
	runOn := strings.TrimSpace(it.RunOn) != ""
	for _, ph := range change.Phases {
		if kept, ok := held[ph.Name]; ok {
			if runOn {
				// The run's step keeps the state the server holds, but its kind
				// and words are the run's: a phase the factory made from its
				// stock `plan` must not dress a run step of the same name.
				kept.Kind, kept.Note = ph.Kind, ph.Note
			}
			phases = append(phases, kept)
			continue
		}
		// A task keeps its instructions on the copy that follows the runner's
		// own writes ([echoes]); the factory's copy already holds every task
		// its door added, and keeps its own.
		phases = append(phases, factory.Phase{Name: ph.Name, Kind: ph.Kind, State: factory.PhasePending, Note: ph.Note, Task: ph.Task})
	}
	stages := append([]factory.Stage(nil), change.Stages...)
	// A PERSON'S MODEL PICK OUTLIVES A RUNNER'S RESHAPE: a runner never sends
	// one (client.PrepareWorkerReport), so each step keeps the pick it had.
	for i := range stages {
		if j := factory.StageIndex(it.Stages, stages[i].Name); j >= 0 && stages[i].Model == "" {
			stages[i].Model = it.Stages[j].Model
		}
		// WHO MAY PASS AN APPROVE STEP, AND WHOM IT WAITS ON, ARE THE
		// SERVER'S: a worker's reshape never widens them.
		if j := factory.StageIndex(it.Stages, stages[i].Name); j >= 0 && factory.IsApprove(it.Stages[j]) {
			stages[i].Pass, stages[i].Who = it.Stages[j].Pass, it.Stages[j].Who
		}
	}
	it.Stages = stages
	// A TASK THE FACTORY HOLDS AND THE RUNNER DOES NOT KNOW YET STAYS (task.go),
	// after the phase it followed: the runner laid its steps before the task
	// reached it, and the pull that takes the job next carries it.
	prior := it.Stream.Phases
	it.Stream.Phases = phases
	last := -1
	for _, ph := range prior {
		if k := slices.IndexFunc(it.Stream.Phases, func(p factory.Phase) bool { return p.Name == ph.Name }); k >= 0 {
			last = k
			continue
		}
		if factory.IsTask(ph) {
			last++
			it.Stream.Phases = factory.InsertPhase(it.Stream.Phases, last, ph)
		}
	}
	if it.Stream.Cur >= len(it.Stream.Phases) {
		it.Stream.Cur = max(len(it.Stream.Phases)-1, 0)
	}
	return nil
}

func mergeClaims(it *factory.Item, claims []factory.Claim) {
	// A report can reach a job with no run yet; its claims carry no round.
	round := 0
	if s := it.Stream; s != nil && s.Cur >= 0 && s.Cur < len(s.Phases) {
		round = s.Phases[s.Cur].Round
	}
	for _, claim := range claims {
		claim.Round = round
		if claim.Medium == "policy" {
			it.Policy = mergeClaim(it.Policy, claim)
		} else {
			it.Proof = mergeClaim(it.Proof, claim)
		}
	}
}

func reportQuestion(it *factory.Item, question *factory.Asked, kind string, now time.Time) error {
	if question == nil {
		return nil
	}
	// Usage is already folded. A parked worker's older question cannot undo
	// a person's raise while the authoritative job total is below its cap.
	if kind == "cap" && it.Cap > 0 && factory.JobLifetimeSpent(*it) < it.Cap {
		return nil
	}
	q := *question
	if strings.TrimSpace(q.Question) == "" {
		return fmt.Errorf("question requires text")
	}
	// THE SAME WAIT SENT AGAIN KEEPS ITS CLOCK. A worker parked at its budget
	// sends the cap question again, with no clock of its own, on every later
	// report that carries thread messages, usage or acknowledgements, so the
	// factory still reads it as parked. Stamped with each report's arrival,
	// the one wait moved: needs_you.since moved with it, and every report
	// recorded another needs-you outcome that read as a new wait.
	again := sameWait(*it, q, kind)
	if q.At.IsZero() {
		q.At = now
		if again {
			q.At = it.Asking.At
		}
	}
	q.With = factory.AskedYou
	if q.Stage != "" && kind != factory.QKindSpendStopped {
		i := phaseIndex(it, q.Stage)
		if i < 0 {
			return fmt.Errorf("question names an unknown step")
		}
		it.Stream.Cur = i
		setPhaseState(&it.Stream.Phases[i], factory.PhaseWaiting, now)
	}
	it.Asking = &q
	it.State = factory.StateNeedsYou
	it.Question, it.QKind = q.Question, kind
	if it.QKind == "" {
		it.QKind = qkindStep
	}
	if !again {
		loopSay(it, now, "ask", q.Question)
	}
	return nil
}

// sameWait says q is the question the job already waits on, sent again: the
// person's ask still stands (an answer takes it down), of the same kind, at
// the same step, in the same words. A budget wait is the same wait in new
// words too: its sentence names the cap, and the factory rewords it when a
// raise falls short and keeps the ask's clock (the lease's holdAtJobBudget).
func sameWait(it factory.Item, q factory.Asked, kind string) bool {
	a := it.Asking
	if a == nil || a.With != factory.AskedYou || a.At.IsZero() || it.State != factory.StateNeedsYou {
		return false
	}
	if kind == "" {
		kind = qkindStep
	}
	if it.QKind != kind {
		return false
	}
	if kind != factory.QKindSpendStopped && a.Stage != q.Stage {
		return false
	}
	return kind == "cap" || a.Question == q.Question
}

func reportPR(it *factory.Item, receipt *factory.PullRequest) error {
	if receipt == nil {
		return nil
	}
	if receipt.Number <= 0 || strings.TrimSpace(receipt.URL) == "" {
		return fmt.Errorf("pr requires a positive number and url")
	}
	pr := *receipt
	it.PullRequest = &pr
	it.CommentURL = ""
	return nil
}

func ensureStream(it *factory.Item, now time.Time) {
	if it.Stream == nil {
		it.Stream = &factory.Stream{Started: now}
	}
	if len(it.Stream.Phases) != 0 {
		return
	}
	for _, st := range it.Stages {
		if st.On && (factory.FileCondition(st) || factory.Fits(st, *it)) {
			it.Stream.Phases = append(it.Stream.Phases, factory.Phase{Name: st.Name, Kind: kindOf(st), State: factory.PhasePending, Note: st.Ask})
		}
	}
}

// sentBackPhase says the phase is the step a request for changes adds to a
// landed run: a conversation named prove, prove2, …
func sentBackPhase(ph factory.Phase) bool {
	rest, ok := strings.CutPrefix(ph.Name, "prove")
	if !ok || (ph.Kind != "" && ph.Kind != factory.StageChat) {
		return false
	}
	if rest == "" {
		return true
	}
	n, err := strconv.Atoi(rest)
	return err == nil && n > 1
}

func phaseIndex(it *factory.Item, name string) int {
	for i, ph := range it.Stream.Phases {
		if ph.Name == name {
			return i
		}
	}
	return -1
}

func reportStep(it *factory.Item, step factory.StageReport, now time.Time) error {
	i := phaseIndex(it, step.Name)
	if i < 0 {
		return fmt.Errorf("report names an unknown step")
	}
	// A PHASE THE FACTORY PUT IN THE RUN THAT IS NOT ONE OF THE JOB'S STAGES IS
	// STILL ITS STEP: an extra task (task.go), or a request for changes'
	// prove ([sendBackStored]). A runner's report of it invents nothing.
	// Refused as unknown, every Request changes on a job a worker ran lost
	// its results and stopped the job on "results not saved".
	st, index := factory.PhaseStage(*it, it.Stream.Phases[i])
	if index < 0 && !factory.IsTask(it.Stream.Phases[i]) && !sentBackPhase(it.Stream.Phases[i]) {
		return fmt.Errorf("report names an unknown step")
	}
	if step.State == factory.PhaseSkipped {
		if st.Kind == factory.StageGate && (!factory.FileCondition(st) || factory.Fits(st, *it)) {
			return fmt.Errorf("an approve step requires a person's answer or an unmatched file condition")
		}
		step.Result, step.Verification, step.Failure = nil, nil, nil
	}
	// Approval remains a person's door; an executing worker cannot answer it.
	if st.Kind == factory.StageGate && (step.State == factory.PhaseDone || step.Result != nil) {
		return fmt.Errorf("an approve step requires a person's answer")
	}
	switch step.State {
	case "", factory.PhasePending, factory.PhaseRunning, factory.PhaseDone, factory.PhaseSkipped, factory.PhaseFailed, factory.PhaseWaiting:
	default:
		return fmt.Errorf("unknown step state")
	}
	if step.Round < 0 {
		return fmt.Errorf("step round must not be negative")
	}
	ph := &it.Stream.Phases[i]
	if err := applyRoundModelCosts(ph, step.RoundModelCosts); err != nil {
		return err
	}
	if step.RoundCosts != nil {
		if err := applyRoundCosts(it, ph, step.RoundCosts); err != nil {
			return err
		}
	} else if step.Result != nil && ph.RoundCosts != nil {
		// Cost already books this legacy receipt; retain it so later tables
		// cannot charge the same round again.
		round := max(1, step.Round)
		ph.RoundCosts[round] = max(ph.RoundCosts[round], step.Result.Spent)
	}
	newLoop := step.State == factory.PhasePending && step.Round > ph.Round
	previous := *ph
	ph.Verification = nil
	if step.Chat != "" {
		ph.Chat = step.Chat
	}
	if step.State != "" {
		if step.State == factory.PhaseSkipped {
			skipPhase(it, ph, step.SkipReason, now)
		} else {
			setPhaseState(ph, step.State, now)
		}
	}
	// WHEN THE ROUND BEGAN IS THE WORKER'S CLOCK, not this report's arrival:
	// the report comes after the round has run a while. It lands before the
	// result, so the round line folded below carries it.
	if !step.Started.IsZero() {
		ph.Started = step.Started
	}
	if step.Round > 0 {
		if step.Round != ph.Round {
			// A new round has handed out no copies yet.
			ph.Copies = nil
			// Nor ended any check.
			ph.Checks = nil
		}
		ph.Round = step.Round
	}
	if step.RoundLimit > 0 {
		if newLoop {
			ph.RoundLimit = step.RoundLimit
		} else {
			ph.RoundLimit = max(ph.RoundLimit, step.RoundLimit)
		}
	}
	// A QUESTION STANDS WHERE IT WAS ASKED. A later report of another step (a
	// finished step's cost or chat settling) does not move the run off the
	// step that waits on the person: the answer reads the current step, and
	// the owner's #22 had its approval look at the plan, find nothing waiting
	// and leave the approve step waiting while the run went on.
	if !waitsElsewhere(it, i) {
		it.Stream.Cur = i
	}
	if step.Result != nil {
		if step.Result.Edit != nil {
			return fmt.Errorf("worker reports cannot change the pipeline")
		}
		// THE SERVER WORKS EVERY CARRY OUT ITSELF ([factory.CarryAccepted]):
		// whatever the worker marked is dropped, and a claim is carried only
		// on this report's own receipt of the exact check against the
		// owner's acceptance on an earlier step. The worker's word, and the
		// claim it reports, are never the evidence.
		res := *step.Result
		res.Claims = factory.CarryAccepted(*it, i, res)
		foldResult(it, st, i, res, now)
	}
	// This snapshot describes the current report, not the result folded above.
	ph.Verification = step.Verification
	reportAcceptance(it, i, st, step, previous)
	// A step its own rule passed says so here too: a worker's copy keeps
	// its pass, which no report carries.
	factory.StampRulePass(it, i, st)
	if step.Copies != nil {
		c := *step.Copies
		ph.Copies = &c
	}
	if step.Checks != nil {
		c := *step.Checks
		c.Checks = append([]factory.CheckEnd(nil), c.Checks...)
		ph.Checks = &c
	}
	if ph.State == factory.PhaseSkipped || ph.State == factory.PhaseDone || ph.State == factory.PhaseFailed || ph.State == factory.PhasePending {
		ph.Verification = nil
	}
	if len(step.Rounds) > 0 {
		// Merge by conversation identity. A restarted worker may have only a
		// suffix; it must not erase tries already acknowledged by the service.
		for _, line := range step.Rounds {
			factory.NoteRound(ph, factory.RoundLinesMost, line)
		}
	}
	if step.Failure != nil {
		f := *step.Failure
		if f.Step == "" {
			f.Step = step.Name
		}
		factory.StampFailure(it, f)
		// A STOP THE RUNNER'S LOOP MADE IS A PERSON'S STOP HERE TOO. Only a
		// person's word writes a failure coded stopped on a runner (a cancel
		// out of attempts, a no to the budget, a no with nothing to send
		// back to); its mark stays on the runner's copy, which no report
		// carries, and this copy read the job as failed in Needs you.
		if f.Code == factory.CodeStopped {
			factory.MarkPersonStopped(it)
			it.Asking = nil
		}
	}
	return nil
}

// reportAcceptance keeps an answer given here. For a verifier finished short
// of its rule, the service decides Auto under the job lock against the current
// mode and the result it kept. A worker never names the actor.
func reportAcceptance(it *factory.Item, i int, st factory.Stage, step factory.StageReport, previous factory.Phase) {
	ph := &it.Stream.Phases[i]
	factory.KeepAcceptance(ph, previous.Accepted)
	if step.State != factory.PhaseDone || step.Result == nil || step.Result.Checkpoint || step.Round < 1 {
		return
	}
	if previous.Round == step.Round {
		// Replaying a completion must neither grant a fresh acceptance nor
		// put unresolved notes back on an already accepted result.
		if previous.State == factory.PhaseDone {
			if ph.Accepted != nil && previous.Result != nil {
				ph.Note, ph.Result.Notes = previous.Note, previous.Result.Notes
			}
			return
		}
		if previous.Accepted != nil || previous.State == factory.PhaseWaiting ||
			(previous.Verification != nil && previous.Verification.State == "incomplete") {
			return
		}
	}
	if ph.Passed != nil || !factory.Automatic(*it) || !factory.VerifiesWork(st) ||
		!factory.AcceptableStep(*it, i) || factory.Met(st, *ph.Result) {
		return
	}
	why, detail := stepShort(ph.Name, st, ph.Round, *ph.Result)
	if detail != "" {
		why += ": " + detail
	}
	ph.Note = acceptedNote(factory.AcceptStep(ph, "Auto: "+why, factory.AcceptedByAuto, ph.At))
}

// waitsElsewhere says the job waits on the person at a step other than i: a
// question stands and the current step is waiting on it.
func waitsElsewhere(it *factory.Item, i int) bool {
	s := it.Stream
	if it.State != factory.StateNeedsYou || strings.TrimSpace(it.Question) == "" || s.Cur == i || s.Cur < 0 || s.Cur >= len(s.Phases) {
		return false
	}
	return s.Phases[s.Cur].State == factory.PhaseWaiting
}

// ApplyReportAccounting settles an execution refusal without installing any
// reported stage, round, result, or state transitions.
func ApplyReportAccounting(it *factory.Item, report factory.RunReport) error {
	if math.IsNaN(report.Cost) || math.IsInf(report.Cost, 0) || report.Cost < 0 {
		return fmt.Errorf("cost must be a finite nonnegative dollar amount")
	}
	if _, err := acceptModelQuote(it, report.ModelQuote); err != nil {
		return err
	}
	if it.Stream == nil {
		it.Stream = &factory.Stream{}
	}
	for _, step := range report.Stages {
		i := phaseIndex(it, step.Name)
		if i >= 0 && len(step.RoundCosts) != 0 {
			if err := applyRoundModelCosts(&it.Stream.Phases[i], step.RoundModelCosts); err != nil {
				return err
			}
			if err := applyRoundCosts(it, &it.Stream.Phases[i], step.RoundCosts); err != nil {
				return err
			}
		}
	}
	addCost(it, report.Cost)
	applyModelUses(it, report.Models)
	return nil
}

func applyRoundCosts(it *factory.Item, ph *factory.Phase, costs map[int]float64) error {
	for round, spent := range costs {
		if round < 1 || math.IsNaN(spent) || math.IsInf(spent, 0) || spent < 0 {
			return fmt.Errorf("round cost must have a positive round and finite nonnegative dollars")
		}
	}
	before := ph.StepCost()
	if ph.RoundCosts == nil {
		ph.RoundCosts = make(map[int]float64)
	}
	for round, spent := range costs {
		ph.RoundCosts[round] = max(ph.RoundCosts[round], spent)
	}
	addCost(it, max(0, ph.StepCost()-before))
	return nil
}

// applyRoundModelCosts keeps a worker's cumulative round costs by answering
// model on the step ([factory.Phase.RoundModelCosts]), the larger of each
// receipt, so a repeated report never books a model twice. They name the
// models only: the dollars are booked once, through the round table. A row
// that is not a named model's finite, nonnegative cost in a positive round
// refuses the report before anything is kept.
func applyRoundModelCosts(ph *factory.Phase, costs map[int]map[string]float64) error {
	for round, models := range costs {
		for model, spent := range models {
			if round < 1 || strings.TrimSpace(model) == "" || math.IsNaN(spent) || math.IsInf(spent, 0) || spent < 0 {
				return fmt.Errorf("round model cost must name a model in a positive round with finite nonnegative dollars")
			}
		}
	}
	for round, models := range costs {
		for model, spent := range models {
			if ph.RoundModelCosts == nil {
				ph.RoundModelCosts = make(map[int]map[string]float64)
			}
			if ph.RoundModelCosts[round] == nil {
				ph.RoundModelCosts[round] = make(map[string]float64)
			}
			model = strings.TrimSpace(model)
			ph.RoundModelCosts[round][model] = max(ph.RoundModelCosts[round][model], spent)
		}
	}
	return nil
}

func addCost(it *factory.Item, usd float64) { it.Stream.Spent += usd }

// applyModelUses adds a report's model rows where the job's spend is. The
// dollars arrive through round tables and Cost; these rows identify the model.
func applyModelUses(it *factory.Item, rows []factory.ModelUse) {
	if it == nil {
		return
	}
	for _, row := range rows {
		factory.AddModelUse(it, row.Model, row.USD, row.Calls, row.Input, row.Output)
	}
}

// foldResult is the persisted half of fold; the local loop also keeps its
// in-memory prior results, while a worker carries those in its own runner.
func foldResult(it *factory.Item, st factory.Stage, i int, res factory.StageResult, now time.Time) {
	if res.Checkpoint {
		return
	}
	ph := &it.Stream.Phases[i]
	ph.Verification = nil
	if res.Chat != "" {
		ph.Chat = res.Chat
	}
	// THE RESULT OUTLIVES THE PROCESS: a run revived after a restart
	// reads it back ([Runner.revive]), so later steps keep their
	// `before this stage` lines.
	kept := res
	kept.Edit = nil
	if len(kept.Output) > factory.ResultOutputMost {
		kept.Output = strings.ToValidUTF8(kept.Output[:factory.ResultOutputMost], "")
	}
	ph.Result = &kept
	round := ph.Round
	if round < 1 {
		round = 1
	}
	word, reason := factory.TryResult(st, res)
	factory.NoteRound(ph, factory.RoundLinesMost, factory.RoundLine{
		Rejected: !factory.Met(st, res) && res.ExecutionBlocked == "", Round: round, Summary: factory.RoundSummary(kept), At: now, Started: ph.Started, Chat: res.Chat,
		Result: word, Reason: reason, Tests: cloneTests(kept.Tests), Cases: factory.CloneTestCases(kept.Cases),
	})
	it.Stream.Findings = res.Findings
	sheet := makesSheet(st)
	for _, cl := range res.Claims {
		switch {
		case cl.Medium == "policy" && sheet:
			it.Policy = mergeClaim(it.Policy, cl)
		case sheet:
			it.Proof = mergeClaim(it.Proof, cl)
		default:
			if text := oneLine(cl.Text); text != "" {
				loopSay(it, now, "thought", "claimed: "+text)
			}
		}
	}
	if line := loopFirstLine(res.Output); line != "" {
		tone := "said"
		if kindOf(st) == factory.StageCheck {
			tone = "test"
		}
		// A REPORT THE FACTORY MADE IS NEVER READ AS THE STEP'S OWN WORDS
		// (stagereport.go).
		who := st.Name
		if res.Inferred {
			who += " (" + factory.ReportedForTheStep + ")"
		}
		loopSay(it, now, tone, who+": "+line)
	}
	if !factory.Met(st, res) && res.Done {
		ph.Note = shortfall(res)
	}
	// THE PLAN'S DECLARED FILE LIST IS THE BRIEF'S, and only a finished plan
	// round speaks for it. A completed plan that declares none CLEARS the
	// cached list (unknown is not the previous plan's files); a partial report
	// leaves what is known. Readers derive from the saved result
	// ([factory.PlanFilesOf]); the cache remains for older builds reading the
	// same persisted item.
	if res.Done && strings.EqualFold(strings.TrimSpace(st.Name), "plan") {
		it.PlannedFiles = res.PlanFiles()
	}
}

// skipPhase discards this step's earlier evidence when its condition no longer fits.
func skipPhase(it *factory.Item, ph *factory.Phase, reason string, now time.Time) {
	if ph.Result != nil {
		claims := ph.Result.Claims
		stale := func(c factory.Claim) bool {
			return slices.ContainsFunc(claims, func(old factory.Claim) bool { return claimKey(old.Text) == claimKey(c.Text) })
		}
		it.Proof = slices.DeleteFunc(slices.Clone(it.Proof), stale)
		it.Policy = slices.DeleteFunc(slices.Clone(it.Policy), stale)
	}
	if it.Change != nil {
		change := *it.Change
		change.Tests = slices.DeleteFunc(slices.Clone(change.Tests), func(c factory.StepTests) bool { return c.Step == ph.Name })
		it.Change = &change
	}
	setPhaseState(ph, factory.PhaseSkipped, now)
	ph.SkipReason = reason
	ph.Note, ph.Result, ph.Failure = "", nil, nil
}

// setPhaseState moves a phase and stamps its finish. Done, skipped and failed are the
// ends the brief's clock reads (step.at). Pending and running clear a stamp,
// so a step sent back does not keep the time it ended before. Waiting leaves
// the stamp alone: a question is not an ending. Pending also clears when the
// step began (step.started_at): a step sent back has not started again until
// its next round does, and running leaves it to the round that sets it
// ([floorLoop.runPhase]), since an answer that puts a step running again is
// not a new round.
func setPhaseState(ph *factory.Phase, state factory.PhaseState, now time.Time) {
	ph.State = state
	if state != factory.PhaseDone {
		// Who passed an approve step, and an acceptance, are true only while
		// the step stays done.
		ph.Passed, ph.Accepted = nil, nil
	}
	if state != factory.PhaseSkipped {
		ph.SkipReason = ""
	}
	if state == factory.PhaseSkipped || state == factory.PhaseDone || state == factory.PhaseFailed || state == factory.PhasePending {
		ph.Verification = nil
	}
	switch state {
	case factory.PhaseDone, factory.PhaseSkipped, factory.PhaseFailed:
		ph.At = now
	case factory.PhaseRunning:
		ph.At = time.Time{}
	case factory.PhasePending:
		ph.At, ph.Started = time.Time{}, time.Time{}
	}
}

// FinishReport uses the local runner's landing gate before releasing a hold.
// A worker may report interruption or a question, but cannot approve proof.
func FinishReport(it *factory.Item, state factory.State, now time.Time) error {
	if it.State == factory.StateNew && it.Stream != nil && !it.Stream.Ended.IsZero() {
		return nil
	}
	// A folder job already finished on its local branch ([LandInFolder]) stays
	// finished: the worker that still held it when the person approved reports
	// after the approval, and that report neither puts it back at the gate nor
	// is refused, which would strand the worker's lease.
	if factory.FolderOf(*it) != "" && it.State == factory.StateShipped && it.PullRequest == nil && it.Stream != nil && !it.Stream.Ended.IsZero() {
		return nil
	}
	// A paused drive releases its lease without ending the saved run. A
	// resume already queued by the person must survive that release too.
	if state == factory.StateNew && (storedPaused(*it) || it.State == factory.StateQueued) {
		return nil
	}
	ensureStream(it, now)
	switch state {
	case "", factory.StateLanded:
		landItem(it, now)
		// A task asked for while the last round was ending runs before
		// anything is published (task.go).
		landedWithTask(it)
	case factory.StateShipped:
		// A JOB AN AGENTFIELD REASONER RAN IS DONE WHEN ITS RUN SUCCEEDED: it
		// has no change here for a person to approve, so there is no proof
		// to wait on.
		if strings.TrimSpace(it.RunOn) != "" || factory.AgentFieldPipeline(*it) {
			it.State = factory.StateShipped
			// Completion is authoritative here, even when an older worker reports no timestamp.
			it.DoneAt = factory.AgentFieldEnded(*it, now)
			it.Question, it.QKind = "", ""
			it.Asking = nil
			it.Stream.Ended = now
			it.Stream.Paused = false
			return nil
		}
		if it.FollowUp != nil && it.FollowUp.State == "healthy" && it.FollowUp.Readiness != nil && it.FollowUp.Readiness.State == "checked" && !ExternalPRHeadChecked(*it) {
			return fmt.Errorf("checked PR snapshot changed before completion")
		}
		if ExternalPRHeadChecked(*it) {
			if it.Question != "" || it.Asking != nil {
				return fmt.Errorf("a pending decision must be resolved before completing the PR review")
			}
			if err := factory.ReadinessGate(*it); err != nil {
				return err
			}
			found := false
			for _, ph := range it.Stream.Phases {
				if ph.Name == factory.FollowPRStep && ph.Result != nil {
					if err := factory.ValidateReadinessReview(*it, *ph.Result); err != nil {
						return err
					}
					found = true
				}
			}
			if !found {
				return fmt.Errorf("current-head review report is missing")
			}
			it.State = factory.StateShipped
			it.Question, it.QKind = "", ""
			it.Asking = nil
			it.Stream.Ended = now
			it.Stream.Paused = false
			return nil
		}
		// A folder job's worker ships it locally ([finishInFolder]); there
		// is no proof approval for the factory to hold it to, except in
		// Manual, which holds every job there ([factory.FolderWaitsForApproval]).
		if (factory.FolderOf(*it) == "" || factory.FolderWaitsForApproval(*it)) && (factory.NeedsPublishApproval(*it) || len(it.Proof) == 0 || !clean(*it)) {
			return fmt.Errorf("job requires proof approval")
		}
		landItem(it, now)
	case factory.StateNeedsYou:
		if it.Question == "" {
			return fmt.Errorf("job requires a question")
		}
		it.State = state
		it.Stream.Ended = now
	case factory.StateNew, factory.StateDismissed:
		if state == factory.StateNew && !factory.StoppedByPerson(*it) && !explained(it, now) {
			// The worker's separate refusal report may never have arrived.
			// Keep an explanation with the completion that returns it to Backlog.
			words := "Runner returned this job to Backlog without completing it. Start it to try again."
			if it.Failure != nil {
				words = "Runner ended this job without completing it: " + it.Failure.Detail
			}
			loopSay(it, now, "said", words)
		}
		it.State = state
		it.Stream.Ended = now
	default:
		return fmt.Errorf("unknown final job state")
	}
	return nil
}

// finishInFolder ends a folder job on its local branch ([landItem]): done,
// nothing asked of anyone, every step that was waiting passed.
func finishInFolder(it *factory.Item, dir string, now time.Time) bool {
	it.State = factory.StateShipped
	it.Question, it.QKind = "", ""
	it.Asking = nil
	it.Approval = nil
	it.DoneAt = now
	it.Stream.Ended = now
	it.Stream.Paused = false
	if n := len(it.Stream.Phases); n > 0 {
		it.Stream.Cur = n - 1
	}
	if g := factory.LandingGate(*it); g >= 0 && it.Stream.Phases[g].State != factory.PhaseDone {
		setPhaseState(&it.Stream.Phases[g], factory.PhaseSkipped, now)
		it.Stream.Phases[g].SkipReason = "nothing to publish from a folder on this computer"
	}
	loopSay(it, now, "ok", factory.FolderFinishedWords(JobBranch(*it), dir))
	return true
}

// LandInFolder is the person's approval of a folder job held at its proof
// gate ([factory.FolderWaitsForApproval]): the proof gate's own check and
// mark ([approveStored]), then the job finished on its local branch. Nothing
// is published.
func LandInFolder(it *factory.Item, edited bool, now time.Time) error {
	dir := factory.FolderOf(*it)
	if dir == "" || it.PullRequest != nil {
		return fmt.Errorf("%s is not a job on a folder of this computer", it.Ref())
	}
	if err := approveStored(it, edited, now); err != nil {
		return err
	}
	finishInFolder(it, dir, now)
	return nil
}

// JobBranch is the branch a job's work is on: the one its worktree recorded,
// else the name it would be given.
func JobBranch(it factory.Item) string {
	if b := recordedWorkBranch(it); b != "" {
		return b
	}
	return branchFor(it)
}

// logShippedHabit is the log's line for a job that shipped itself.
const logShippedHabit = "shipped · habit · proof all green"

func landItem(it *factory.Item, now time.Time) bool {
	// A JOB ON A FOLDER OF THIS COMPUTER FINISHES WHERE IT LANDS (owner
	// decision 2, 2026-11-17): nothing is published, so there is no approval
	// to wait on. The work stays on the job's own branch in that folder with
	// its proof beside it, and the job is done; a pull request is a separate,
	// later choice ("Open a pull request", factory.FolderGitHub).
	// Manual holds it at its proof approval as it holds every job
	// ([factory.FolderWaitsForApproval]); the approval lands it on that
	// branch ([LandInFolder]).
	if dir := factory.FolderOf(*it); dir != "" && it.PullRequest == nil && !factory.FolderWaitsForApproval(*it) {
		return finishInFolder(it, dir, now)
	}
	it.State = factory.StateLanded
	if it.FollowUp != nil && (it.FollowUp.State == "queued" || it.FollowUp.State == "running") {
		f := *it.FollowUp
		f.State, f.Reason = "waiting_approval", "Repair and proof passed locally; updating the existing PR."
		if factory.ReadinessPending(*it) {
			f.State, f.Reason = "ready_approval", factory.ReadinessApprovalWords(*it)
		}
		it.FollowUp = &f
	}
	it.Question, it.QKind = "", ""
	it.Asking = nil
	it.Stream.Ended = now
	it.Stream.Paused = false
	if n := len(it.Stream.Phases); n > 0 {
		it.Stream.Cur = n - 1
		if it.PullRequest == nil && it.Stream.Phases[n-1].Name == factory.FollowPRStep && n > 1 {
			it.Stream.Cur = n - 2
		}
	}
	// THE APPROVE STEP A RUN LANDS AT WAITS FOR ITS ANSWER. The proof approval
	// passes it ([approveStored]); until then it is the wait the page shows,
	// on the local runner and on a worker alike (a worker never reports an
	// approve step, so this is where the service's copy learns it).
	if g := factory.LandingGate(*it); g >= 0 {
		setPhaseState(&it.Stream.Phases[g], factory.PhaseWaiting, now)
		it.Stream.Cur = g
	}
	// THE CHANGE IS CHECKED AGAINST THE RULES BEFORE ANYTHING IS PUBLISHED: a
	// changed file an ask-first or never path names waits for the person, in
	// Auto ([factory.AutonomyBlockReason]) and as a habit alike.
	// What it found is kept for the job's ◆ Before publishing row; a change
	// that could not be read, or a job with no rules to judge it by, found
	// nothing, so it says nothing rather than "passed".
	it.RuleHold = ChangeRuleHold(*it)
	switch {
	case it.RuleHold != "":
		it.SetPublishCheck(factory.CheckAsked)
	case changeJudged(*it):
		it.SetPublishCheck(factory.CheckPassed)
	case it.RuleChecks != nil:
		it.RuleChecks.Publish, it.RuleChecks.PublishHead = "", ""
	}
	if it.FollowUp == nil && it.RuleHold == "" && !factory.NeedsPublishApproval(*it) && len(it.Proof) > 0 && clean(*it) {
		it.State = factory.StateShipped
		loopSay(it, now, "ok", logShippedHabit)
		return true
	}
	if factory.ReadinessPending(*it) {
		loopSay(it, now, "said", factory.ReadinessApprovalWords(*it))
		return false
	}
	if factory.Automatic(*it) {
		loopSay(it, now, "said", sayAutoLanded)
	} else {
		loopSay(it, now, "said", sayLanded)
	}
	return false
}

// ExternalPRHeadChecked is completion of an inspection of an already-published
// ready PR, not an outward action or a worker's substitute publication consent.
func ExternalPRHeadChecked(it factory.Item) bool {
	f, p := it.FollowUp, it.PullRequest
	return f != nil && f.Kind == "readiness" && f.State == "healthy" && f.Readiness != nil && f.Readiness.External && f.Readiness.State == "checked" && p != nil && !p.Draft && p.State == factory.PROpen && p.HeadSHA == it.HeadCommit && p.HeadSHA == f.Readiness.Head && p.ReadinessKey != "" && p.ReadinessKey == f.Readiness.Key
}

// A held attempt may refresh its captured remote head or review snapshot before
// work. Accept only the same PR and attempt, following the previous captured
// head; never overwrite a third, newer service observation or publication.
func applyFollowObservation(it *factory.Item, report factory.RunReport) error {
	f, next, pr := it.FollowUp, report.FollowUp, report.PR
	// THE SERVICE MAY HAVE READ THE NEW HEAD BEFORE THE RUNNER DID. A round
	// started by a rerun or an answer keeps the head its follow-up was made
	// on; the runner reads the forge, finds the head moved and says so. When
	// the poller had already written that same head on the job, the runner's
	// copy of the pull request had not changed, its report carried none, and
	// the moved follow-up was refused as "follow-up identity changed": the
	// round lost its results (found by the scenario tests, 2026-11-17). The
	// head the service holds is the observation.
	if pr == nil && f != nil && next != nil && it.PullRequest != nil && f.HeadSHA != next.HeadSHA && it.PullRequest.HeadSHA == next.HeadSHA {
		pr = it.PullRequest
	}
	if f == nil || next == nil || f.Attempt != next.Attempt || pr == nil {
		return nil
	}
	moved := f.HeadSHA != next.HeadSHA
	snapshot := f.Kind == "readiness" && f.Readiness != nil && next.Readiness != nil && f.Readiness.Key != next.Readiness.Key
	if !moved && !snapshot {
		return nil
	}
	old := it.PullRequest
	if it.Publishing || old == nil || old.Number != pr.Number || old.URL != pr.URL || pr.HeadSHA != next.HeadSHA || (old.HeadSHA != f.HeadSHA && old.HeadSHA != pr.HeadSHA) || (moved && next.ObservedFrom != f.HeadSHA) {
		return fmt.Errorf("follow-up observation no longer matches the held PR attempt")
	}
	if err := reportPR(it, pr); err != nil {
		return err
	}
	f.HeadSHA, f.ObservedFrom = next.HeadSHA, next.ObservedFrom
	if snapshot || moved {
		it.Approval = nil
		it.ResetChecks()
		if f.Kind == "readiness" && next.Readiness != nil {
			if pr.ReadinessKey == "" || next.Readiness.Key != pr.ReadinessKey || next.Readiness.Head != pr.HeadSHA {
				return fmt.Errorf("complete current-head review material is required")
			}
			f.Readiness = &factory.PRReadiness{Key: pr.ReadinessKey, Head: pr.HeadSHA, State: "reviewing", External: pr.HeadSHA != it.HeadCommit}
		}
	}
	return nil
}

// PlanRuleHold is why the approval it waits on is a person's by the rules the
// job started under ([pipeline.PlanHold]), or "": only an approve question at
// the plan's approve step ([factory.PlanGate]) can be held, and only by that
// plan's files. A landed job is held by its change instead ([landItem]).
func PlanRuleHold(it factory.Item) string {
	if it.QKind != factory.QKindApprove {
		return ""
	}
	gate, prev := factory.ApproveBackTarget(it.Stream)
	if gate < 0 || prev < 0 || factory.PlanGate(it.Stream.Phases) != gate {
		return ""
	}
	return pipeline.PlanHold(it.StartRules, factory.PlanFilesOf(it))
}

// ChangeRuleHold is why a landed job's publication is a person's by the rules
// it started under ([pipeline.ChangeHold]): the files its change really
// touches, read from the diff, not from what the plan said it would touch.
func ChangeRuleHold(it factory.Item) string {
	if it.Change == nil {
		return ""
	}
	files := make([]string, 0, len(it.Change.Files))
	for _, f := range it.Change.Files {
		files = append(files, f.Path)
	}
	return pipeline.ChangeHold(it.StartRules, files)
}

// changeJudged says whether [ChangeRuleHold] had anything to judge: the run's
// change, read, with files, and the rules the job started under, read. Rules
// the repository's file could not give ([factory.StartRules.Unread]) leave its
// protected paths unknown, so the change was not judged against them.
func changeJudged(it factory.Item) bool {
	return it.Change != nil && len(it.Change.Files) > 0 && it.StartRules != nil && !it.StartRules.Unread
}

// reportedAgentFieldRun is the run record a runner reported, kept on the
// factory's job beside what only the factory knows.
//
//   - THE PEOPLE'S DECISIONS ARE THE FACTORY'S: a runner's copy of the run
//     never carries the ones it was not there to see.
//   - AN ANSWER ON ITS WAY IS NOT ASKED AGAIN. A person answered the pause on
//     this factory and the runner has not yet carried it to the control plane,
//     so the runner's reading still says the run waits; that older reading
//     does not put the question back in front of the person.
//   - A REFUSED ANSWER IS SAID. When the control plane would not take the
//     answer, the question stands again and the job says why, once.
func reportedAgentFieldRun(it *factory.Item, old *factory.AgentFieldRun, reported factory.AgentFieldRun, now time.Time) *factory.AgentFieldRun {
	run := reported
	if old != nil {
		run.Decisions = old.Decisions
	}
	if w := run.Waiting; w != nil && factory.AgentFieldAnswerFor(&run, w.Execution, w.RequestID) != nil {
		run.Waiting = nil
	}
	if f := run.Refused; f != nil && (old == nil || old.Refused == nil || !old.Refused.At.Equal(f.At)) {
		loopSay(it, now, "said", "the AgentField control plane did not take the answer: "+f.Words)
	}
	return &run
}

// cloneTests is a copy of t, nil for none, so a round line never shares the
// result's counts.
func cloneTests(t *factory.TestCounts) *factory.TestCounts {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

// explained reports whether the log already ends on this return's reason: a
// line this completion wrote just before, the worker's refusal (reported on
// its own just before this completion, [factory.RefusedLine]), or a line that
// says the job's recorded failure.
// A Backlog return then carries that one explanation, not it and a generic
// one. Any other last line, a failure from an earlier step included, does not
// explain the return.
func explained(it *factory.Item, now time.Time) bool {
	if it.Stream == nil || len(it.Stream.Log) == 0 {
		return false
	}
	last := it.Stream.Log[len(it.Stream.Log)-1]
	if strings.TrimSpace(last.Text) == "" {
		return false
	}
	return last.At.Equal(now) || factory.LineExplainsReturn(*it, last)
}
