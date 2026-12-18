package factory

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

const FollowPRStep = "followpr"
const DefaultPRRepairAttempts = 3

const FollowBlockedBudget = "budget"
const FollowBlockedAttempts = "attempts"

// FollowUpUpdateWaiting says a landed job holds a Follow PR repair that passed
// its checks here and waits only to be pushed to its existing pull request.
// That wait outranks the pull request's own conflict or changes requested: the
// forge still shows them because the repair that answers them is not pushed
// yet. Read the other way round, nothing could push it and nothing could clear
// them (job 31, 2026-11-17: "PR has a conflict" for hours over a resolved,
// checked merge; Auto never published it and the manager's approve found no
// approval waiting).
func FollowUpUpdateWaiting(it Item) bool {
	return it.State == StateLanded && it.FollowUp != nil && it.FollowUp.State == "waiting_approval"
}

// PRFollowUp keeps the publication record and the PR maintenance cursor.
// Every later tested head receives its own service-side publication approval.
type PRFollowUp struct {
	// UnverifiedChecks is a reader projection from the current round only.
	UnverifiedChecks  int  `json:"unverified_checks,omitempty"`
	CanRetryReadiness bool `json:"can_retry_readiness,omitempty"`
	CheckAccessNoted  bool `json:"check_access_noted,omitempty"`

	Reviewed        map[string]string `json:"reviewed,omitempty"`
	Inspecting      map[string]string `json:"inspecting,omitempty"`
	PendingFeedback int               `json:"pending_feedback,omitempty"`
	Monitoring      string            `json:"monitoring,omitempty"`
	RecoveryVersion int               `json:"recovery_version,omitempty"`
	Readiness       *PRReadiness      `json:"readiness,omitempty"`
	ReviewKey       string            `json:"review_key,omitempty"`
	Kind            string            `json:"kind"`
	State           string            `json:"state"`
	BlockedBy       string            `json:"blocked_by,omitempty"`
	HeadSHA         string            `json:"head_sha,omitempty"`
	BaseSyncSHA     string            `json:"base_sync_sha,omitempty"`
	ObservedFrom    string            `json:"observed_from,omitempty"`
	Attempt         int               `json:"attempt"`
	Limit           int               `json:"limit"`
	Reason          string            `json:"reason"`
	AllowedPaths    []string          `json:"allowed_paths,omitempty"` // legacy context, not a restriction
	Details         string            `json:"details,omitempty"`
	EventKey        string            `json:"event_key,omitempty"`
	Request         string            `json:"request,omitempty"`
	AutoPush        bool              `json:"auto_push,omitempty"`
	PublishConsent  string            `json:"publish_consent,omitempty"`

	// Unmeasured names exact local checks still owed by the next worker.
	// Only the execution guard produces these obligations, never a report.
	Unmeasured []string `json:"unmeasured,omitempty"`

	// Next is the request of the round after the one running now: the tasks
	// asked for while it ran (task.go). The service keeps it; a runner's
	// report never carries it.
	Next string `json:"next,omitempty"`
}
type CIRepairResult struct {
	Decision  string           `json:"decision"`
	Reason    string           `json:"reason"`
	Readiness *ReadinessReview `json:"readiness,omitempty"`
}

func legacyFollowStep(name string) bool {
	for _, prefix := range []string{"ciproof", "citest", "ci"} {
		tail := strings.TrimPrefix(name, prefix)
		if tail == name {
			continue
		}
		if n, e := strconv.Atoi(tail); e == nil && n > 0 {
			return true
		}
	}
	return false
}
func IsCIRepairStage(st Stage) bool { return st.Name == FollowPRStep || legacyFollowStep(st.Name) }

const followPRAsk = "Maintain this issue's existing PR: diagnose CI failures, assess feedback, update its branch when asked and repair blockers; verify the candidate for publication."

// One step, repeated rounds. Legacy phase transcripts remain in the history.
func EnsureFollowPR(it *Item) int {
	if it.Stream == nil {
		it.Stream = &Stream{}
	}
	var phases []Phase
	var stages []Stage
	var label string
	var follow *Phase
	for _, ph := range it.Stream.Phases {
		if ph.Name == FollowPRStep {
			cp := ph
			follow = &cp
			continue
		}
		if legacyFollowStep(ph.Name) {
			if follow == nil {
				follow = &Phase{Name: FollowPRStep, Kind: StageChat, State: PhaseWaiting}
			}
			follow.Rounds = append(follow.Rounds, ph.Rounds...)
			if ph.Chat != "" {
				follow.Chat, follow.State, follow.Note, follow.Result = ph.Chat, ph.State, ph.Note, ph.Result
				follow.Round = len(follow.Rounds) + 1
				follow.Rounds = append(follow.Rounds, RoundLine{Round: len(follow.Rounds) + 1, Chat: ph.Chat, Summary: ph.Note, At: ph.At, Started: ph.Started})
			}
			continue
		}
		phases = append(phases, ph)
	}
	for _, st := range it.Stages {
		if st.Name == FollowPRStep {
			label = st.Label
		}
		if !IsCIRepairStage(st) {
			stages = append(stages, st)
		}
	}
	if follow == nil {
		follow = &Phase{Name: FollowPRStep, Kind: StageChat, State: PhaseWaiting, Note: "Waiting for PR publication."}
	}
	phases = append(phases, *follow)
	stages = append(stages, Stage{Name: FollowPRStep, Label: label, Kind: StageChat, Ask: followPRAsk, Until: UntilProven, Max: 2, On: true, Fixed: true})
	it.Stream.Phases, it.Stages = phases, stages
	if it.Stream.Cur >= len(phases) {
		it.Stream.Cur = len(phases) - 1
	}
	return len(phases) - 1
}
func WatchPublishedPR(it *Item) {
	if it.PullRequest == nil || it.Kind == KindPR || it.Publish != "pr" {
		return
	}
	if it.FollowUp == nil {
		it.FollowUp = &PRFollowUp{Kind: "pr", Limit: DefaultPRRepairAttempts}
	}
	AcknowledgeReview(it)
	f := *it.FollowUp
	f.Request = ""
	f.BaseSyncSHA = ""
	f.BlockedBy = ""
	f.State, f.Reason = "watching", "Watching CI, reviews and merge conflicts automatically. Merge remains your decision."
	if !it.PullRequest.Draft {
		f.Reason = "PR is ready for review. Watching CI, feedback and conflicts; merge remains your decision."
	}
	it.FollowUp = &f
	i := EnsureFollowPR(it)
	it.Stream.Phases[i].State = PhaseWaiting
	it.Stream.Phases[i].Note = f.Reason
}
func followEvent(pr *PullRequest, request string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%t|%s|%s|%s", pr.HeadSHA, pr.Conflict, pr.BaseSHA, pr.ReviewDecision, request)
	for _, c := range pr.CheckRuns {
		fmt.Fprintf(&b, "|%s:%s:%s", c.Name, c.State, c.URL)
	}
	fmt.Fprintf(&b, "|%d:%d:%d", pr.Checks.Passed, pr.Checks.Failed, pr.Checks.Pending)
	for _, r := range pr.Reviews {
		fmt.Fprintf(&b, "|%s:%s:%s:%s", r.By, r.State, r.At.Format(time.RFC3339Nano), r.Body)
	}
	if pr.FeedbackTracked {
		versions, _ := json.Marshal(ReviewVersions(pr))
		fmt.Fprintf(&b, "|%s|%s", versions, pr.ReadinessKey)
	} else {
		fmt.Fprintf(&b, "|%s|%s", pr.Feedback, pr.ReadinessKey)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(b.String())))
}

func prProblemIn(pr *PullRequest, areas ...string) bool {
	for _, p := range pr.Problems {
		if slices.Contains(areas, p.Area) {
			return true
		}
	}
	return false
}

// Compatibility name for the PR maintenance queue. Unchanged observations are quiet.
func QueueCIFollowUp(it *Item, now time.Time) bool {
	if StoppedByPerson(*it) {
		return false
	}
	f, pr := it.FollowUp, it.PullRequest
	if f == nil || pr == nil || (it.DoneHow == "dropped" || it.DoneHow == "closed_locally") {
		return false
	}
	if pr.State == PRMerged || pr.State == PRClosed {
		if f.State == pr.State {
			return false
		}
		f.State = pr.State
		f.Reason = "PR closed without merging."
		if pr.State == PRMerged {
			f.Reason = "PR merged."
		}
		it.State = StateShipped
		it.PausedRecoveryQuestion = ""
		it.Question, it.QKind = "", ""
		it.Asking, it.Failure = nil, nil
		i := EnsureFollowPR(it)
		it.Stream.Phases[i].State = PhaseDone
		it.Stream.Phases[i].Note = f.Reason
		it.Stream.Phases[i].At = now
		it.Stream.Ended = now
		return true
	}
	accessHandled, accessNoted := observeCheckAccess(it, now)
	if accessHandled || PausedDecision(*it) {
		return accessNoted
	}
	if ReadinessPending(*it) && !it.Publishing && !it.Manual && it.Question == "" && it.Asking == nil {
		a := f.Readiness
		if !pr.Draft && pr.State == PROpen && pr.HeadSHA == a.Head && (pr.ReadinessKey == "" || pr.ReadinessKey == a.Key) {
			a.State, a.At = "ready", now
			f.State, f.Reason = "healthy", "PR is ready for review. Watching CI, feedback and conflicts; merge remains your decision."
			it.State = StateShipped
			it.Approval = nil
			it.PublishError = ""
			if it.PublishStatus != nil {
				it.MarkPublishing("opened", "", "", now)
			}
			it.Question, it.QKind = "", ""
			if it.Stream != nil {
				it.Stream.Log = append(it.Stream.Log, LogLine{At: now, Tone: "ok", Text: "PR observed ready for review on GitHub"})
			}
			return true
		}
		if pr.ReadinessKey != a.Key || pr.HeadSHA != a.Head || ReadinessGate(*it) != nil {
			f.Readiness = nil
			f.Kind = "pr"
			f.State = "watching"
			f.EventKey = ""
			f.Reason = "Readiness facts changed; checking the current PR again."
			it.State = StateShipped
			it.Approval = nil
			it.PublishError = ""
			it.PublishStatus = nil
			it.Question, it.QKind = "", ""
			QueueCIFollowUp(it, now)
			return true
		}
	}
	// Observation and repair admission are separate. A parked repair continues
	// to receive facts, but a critical decision or deliberate Stop owns control.
	monitorChanged := accessNoted
	if len(pr.Problems) > 0 {
		reason := "GitHub monitoring incomplete: " + pr.Problems[0].Summary + " Reads will retry automatically."
		monitorChanged = monitorChanged || f.Monitoring != reason
		f.Monitoring = reason
	}
	if pr.FeedbackTracked && !prProblemIn(pr, "feedback", "reviews") {
		// A reopened thread is a new concern even when its text was not edited.
		for _, r := range pr.FeedbackItems {
			if r.Resolved && f.Reviewed[r.ID] != "" {
				delete(f.Reviewed, r.ID)
				monitorChanged = true
			}
		}
		pending := unseenReviews(pr, f.Reviewed)
		monitoring := "Watching CI, review feedback and conflicts."
		if pending > 0 {
			monitoring = fmt.Sprintf("Watching GitHub; %d review updates await follow-up.", pending)
			if pending == 1 {
				monitoring = "Watching GitHub; 1 review update awaits follow-up."
			}
		}
		if len(pr.Problems) > 0 {
			monitoring = f.Monitoring
		}
		monitorChanged = monitorChanged || f.PendingFeedback != pending || f.Monitoring != monitoring
		f.PendingFeedback, f.Monitoring = pending, monitoring
		if f.State == "needs_you" && ReviewPauseRecoverable(*it) && f.Attempt < f.Limit {
			// Only genuinely new actionable revisions can wake an execution pause.
			fresh := false
			for id, v := range ReviewVersions(pr) {
				if f.Inspecting[id] != v && f.Reviewed[id] != v {
					fresh = true
				}
			}
			if fresh {
				it.State = StateShipped
				it.Question, it.QKind = "", ""
				it.Asking, it.Failure = nil, nil
				f.State, f.BlockedBy = "watching", ""
				monitorChanged = true
			}
		}
	}
	if it.Manual || pr.State != PROpen || it.State != StateShipped || (it.Merging != nil && it.Merging.State != MergeFailed) {
		return monitorChanged
	}
	if f.Limit < 1 {
		f.Limit = DefaultPRRepairAttempts
	}
	// Migrate the one unambiguous older spending stop: the combined legacy
	// reason could only mean budget when the repair count is still below limit.
	if f.State == "needs_you" && f.BlockedBy == "" && f.Attempt < f.Limit && f.Reason == "Follow PR reached its repair or spending limit. Take over, or raise the limit and resume." {
		f.BlockedBy = FollowBlockedBudget
	}
	releasedBudget := monitorChanged
	// Only a spending-owned pause may reopen on a fresh observation. Critical
	// questions, Manual control and exhausted attempts retain their own doors.
	//
	// A RAISED BUDGET LIFTS THE STOP IN MANUAL TOO. It used to lift only for a
	// job in Auto, so in Manual the person raised the budget and the job went
	// on saying "raise the budget" (2026-11-17). The raise is the person's own
	// word to go on; what Manual keeps is the approval before a repair is
	// pushed, and that is asked when the round lands.
	if f.State == "needs_you" && f.BlockedBy == FollowBlockedBudget && !RecoveryPaused(*it) && it.Question == "" && it.Cap > JobLifetimeSpent(*it) && f.Attempt < f.Limit {
		f.State, f.BlockedBy = "watching", ""
		f.Reason = "Budget raised. Watching CI, reviews and merge conflicts automatically. Merge remains your decision."
		if it.Stream != nil {
			it.Stream.Phases[EnsureFollowPR(it)].Note = f.Reason
		}
		releasedBudget = true
	}
	if f.State == "needs_you" || f.State == "queued" || f.State == "running" || f.State == "waiting_approval" {
		return releasedBudget
	}
	if pr.HeadSHA == "" {
		return releasedBudget
	}
	key := followEvent(pr, f.Request)

	reviewKey, reviewsKnown, needsReview := followFeedback(pr, f)
	needs := pr.Conflict || needsReview || f.Request != ""
	// A failed policy/material read must not discard current CI or prevent a
	// separate, known repair. Do not label incomplete monitoring as healthy.
	if !needs && !PRHasRepairableCheckFailure(pr) && len(pr.Problems) > 0 {
		reason := pr.Problems[0].Summary
		if pr.Draft {
			reason = "Ready for review blocked: " + reason
		}
		if f.State == "watching" && f.Reason == reason {
			return releasedBudget
		}
		f.State, f.Reason = "watching", reason
		i := EnsureFollowPR(it)
		it.Stream.Phases[i].State, it.Stream.Phases[i].Note = PhaseWaiting, reason
		return true
	}
	if !needs && waitForRepairChecks(pr) {
		reason := PRWaitingWords(pr)
		if f.State != "watching" || f.Reason != reason {
			f.State, f.Reason = "watching", reason
			i := EnsureFollowPR(it)
			it.Stream.Phases[i].Note = reason
			return true
		}
		return releasedBudget
	}
	needs = needs || PRHasRepairableCheckFailure(pr)
	// Monitoring failures and recoveries are independent of repair deduplication.
	if needs && f.EventKey == key && !(pr.FeedbackTracked && needsReview) {
		return releasedBudget
	}
	readinessQueued := false
	if !needs && (pr.Draft || pr.HeadSHA != it.HeadCommit) && pr.ReadinessKey != "" && ReadinessGate(*it) == nil && (f.Readiness == nil || f.Readiness.Key != pr.ReadinessKey) {
		if f.Limit < 1 {
			f.Limit = DefaultPRRepairAttempts
		}
		if f.Attempt >= f.Limit {
			f.BlockedBy = FollowBlockedAttempts
			f.State, f.Reason = "needs_you", "Final readiness review reached its attempt limit. Retry Follow PR or take over."
			return true
		}
		readinessQueued = true
		f.Kind = "readiness"
		f.Readiness = &PRReadiness{Key: pr.ReadinessKey, Head: pr.HeadSHA, State: "reviewing", External: pr.HeadSHA != it.HeadCommit}
		f.Details = pr.ReadinessContext
		needs = true
	}
	if !needs && (pr.HeadSHA != it.HeadCommit || pr.Draft) {
		if it.Cap > 0 && JobLifetimeSpent(*it) >= it.Cap {
			return parkFollowBudget(it)
		}
		// A green external commit still needs complete captured review material.
		reason := "PR head changed. Waiting for complete current-head checks and review material before verification."
		changed := f.State != "watching" || f.Reason != reason
		f.State, f.Reason = "watching", reason
		return changed
	}
	if !needs {
		if f.State == "healthy" {
			return releasedBudget
		}
		f.State, f.Reason = "healthy", PRWaitingWords(pr)
		f.Attempt = 0
		i := EnsureFollowPR(it)
		it.Stream.Phases[i].State = PhaseWaiting
		it.Stream.Phases[i].Note = f.Reason
		return true
	}
	if f.Limit < 1 {
		f.Limit = DefaultPRRepairAttempts
	}
	if f.Attempt >= f.Limit {
		f.BlockedBy = FollowBlockedAttempts
		f.State, f.Reason = "needs_you", "Follow PR reached its repair limit. Retry Follow PR or take over."
		return true
	}
	if it.Cap <= 0 || JobLifetimeSpent(*it) >= it.Cap {
		return parkFollowBudget(it)
	}
	f.BlockedBy = ""
	f.HeadSHA, f.EventKey, f.Attempt = pr.HeadSHA, key, f.Attempt+1
	if reviewsKnown {
		// A round started for CI or a conflict during an incomplete feedback
		// read keeps the last complete review key.
		f.ReviewKey = reviewKey
		if pr.FeedbackTracked {
			f.Inspecting = maps.Clone(ReviewVersions(pr))
		}
	}
	if !readinessQueued {
		f.Kind = "pr"
	}
	f.State, f.Reason = "queued", "Inspecting CI, review feedback and conflicts. Manual will ask before pushing checked fixes to this PR."
	if Automatic(*it) {
		f.Reason = "Inspecting CI, review feedback and conflicts. Auto will record and push checked fixes within this job budget."
	}
	if f.Kind == "readiness" {
		f.Reason = "Final review: checking the current PR diff, description and outstanding feedback before marking it ready for review."
		if pr.NoChecks {
			f.Reason = NoChecksWords + " " + f.Reason
		}
		if !pr.Draft {
			f.Reason = "Checking the changed PR head, diff, description and feedback before resuming monitoring."
		}
	}
	i := EnsureFollowPR(it)
	ph := &it.Stream.Phases[i]
	if ph.Result != nil {
		// A retry starts with a new journal. Keep the full set until one
		// round verifies it on a single checkout. A failure or stale result
		// must not disappear merely because another check is still missing.
		if ph.Result.Done && len(unresolvedChecks(ph.Result.Notes)) == 0 {
			f.Unmeasured = nil
		}
		for _, cmd := range unmeasuredCommands(ph.Result.Notes) {
			if !slices.Contains(f.Unmeasured, cmd) {
				f.Unmeasured = append(f.Unmeasured, cmd)
			}
		}
	}
	ph.Round = max(ph.Round+1, 1)
	ph.State = PhasePending
	ph.Result = nil
	ph.Chat = ""
	ph.At, ph.Started = time.Time{}, time.Time{}
	ph.Note = f.Reason
	it.Stream.Cur = i
	it.Stream.Ended = time.Time{}
	it.Stream.Paused = false
	it.State = StateQueued
	it.Question, it.QKind = "", ""
	it.Asking, it.Failure, it.Approval = nil, nil, nil
	// The queued run is a new one, so no override the person gave the last
	// run carries into it, even when its findings are kept.
	it.Overrides = nil
	if !readinessQueued || f.Readiness.External {
		it.ResetChecks()
	}
	it.Stream.Log = append(it.Stream.Log, LogLine{At: now, Tone: "said", Text: fmt.Sprintf("Follow PR queued · repair %d · PR #%d", f.Attempt, pr.Number)})
	return true
}

// followFeedback reports whether a new review would route an otherwise
// healthy draft into repair instead of the final readiness review.
func followFeedback(pr *PullRequest, f *PRFollowUp) (string, bool, bool) {
	reviewKey := followReviewKey(pr)
	// An incomplete reviews, review-policy or feedback read is not new feedback:
	// its partial facts would change the key now and change it back on recovery,
	// starting a paid round each time. Wait for a complete read.
	reviewsKnown := !prProblemIn(pr, "reviews", "review policy", "feedback")
	needsReview := reviewsKnown && (pr.ReviewDecision == "changes_requested" || pr.Feedback != "") && reviewKey != f.ReviewKey
	if pr.FeedbackTracked {
		needsReview = reviewsKnown && unseenReviews(pr, f.Reviewed) > 0
	}
	return reviewKey, reviewsKnown, needsReview
}

// Budget is a separate recoverable stop; neither the observation nor a cap edit
// grants another repair attempt or authorizes publication.
func parkFollowBudget(it *Item) bool {
	f := it.FollowUp
	const why = "Job budget reached. Raise Budget to continue following this PR. GitHub observations continue."
	changed := f.State != "needs_you" || f.BlockedBy != FollowBlockedBudget || f.Reason != why
	f.State, f.BlockedBy, f.Reason = "needs_you", FollowBlockedBudget, why
	// The Follow PR step says the same, so its note never still reads
	// "watching" while the job waits on the budget.
	if it.Stream != nil {
		i := EnsureFollowPR(it)
		changed = changed || it.Stream.Phases[i].Note != why
		it.Stream.Phases[i].Note = why
	}
	return changed
}
