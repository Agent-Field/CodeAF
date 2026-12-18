package factory

import (
	"fmt"
	"time"
)

// FollowDecision distinguishes instructions that start a new round from a
// question a running step will consume. A permission notice can share the
// old scope kind, but has no asker and must not authorize another round.
func FollowDecision(it Item) bool {
	f := it.FollowUp
	// Older scope notices without an asker may concern an external
	// prerequisite the manager can resolve without asking the person.
	return it.QKind == qkindScope && f != nil && (it.Asking != nil || f.Kind == "readiness" || f.BlockedBy == "verification" || f.BlockedBy == FollowBlockedCheckAccess)
}

// FollowInstructionBlock is shared by the offer, its viewer projection and
// the write. Authority belongs to the stored question on the observed head,
// never to a recommendation in a worker report.
func FollowInstructionBlock(it Item) string {
	f, pr, a := it.FollowUp, it.PullRequest, it.Asking
	switch {
	case !FollowDecision(it) || it.State != StateNeedsYou || f.State != "needs_you" || pr == nil || pr.State != PROpen || JobState(it) != "needs_you":
		return "Follow PR is no longer waiting for instructions."
	case it.Manual || it.Publishing || RecoveryPaused(it) || (it.Merging != nil && it.Merging.State != MergeFailed):
		return "This job cannot start another round right now."
	case f.BlockedBy == FollowBlockedCheckAccess:
		return "Restore access to GitHub checks to continue."
	case a == nil || a.With != AskedYou || a.Stage != FollowPRStep || a.Question != it.Question || it.Question == "":
		return "Follow PR has no pending instruction request."
	case f.HeadSHA == "" || f.HeadSHA != pr.HeadSHA:
		return "The pull request changed. Review the current head before continuing."
	case it.Cap <= 0 || JobLifetimeSpent(it) >= it.Cap:
		return "Raise the job budget before starting another round."
	}
	return ""
}

// FollowMissingChecks reads the active round's measured notes, including
// older jobs whose only record of missing results was saved with that round.
func FollowMissingChecks(it Item) int {
	s, f, pr := it.Stream, it.FollowUp, it.PullRequest
	if !FollowDecision(it) || f.State != "needs_you" || pr == nil || pr.State != PROpen || f.HeadSHA == "" || f.HeadSHA != pr.HeadSHA || s == nil || s.Cur < 0 || s.Cur >= len(s.Phases) {
		return 0
	}
	ph := s.Phases[s.Cur]
	if ph.Name != FollowPRStep || ph.State != PhaseWaiting || ph.Result == nil {
		return 0
	}
	return MissingCheckResults(ph.Result.Notes)
}

// FollowPrompt keeps the decision brief. The whole report stays on the
// follow-up, separate from what is being asked of the person.
func FollowPrompt(it Item) string {
	switch n := FollowMissingChecks(it); n {
	case 0:
		if it.FollowUp != nil && it.FollowUp.Kind == "readiness" {
			return "What should Factory check before finishing the pull request review?"
		}
		return "What should Factory do next on this pull request?"
	case 1:
		return "What should Factory do about the missing check result?"
	default:
		return fmt.Sprintf("What should Factory do about the %d missing check results?", n)
	}
}

// CanRetryReadiness only offers a review of the draft. A new repair,
// incomplete observations or a take-over cannot use that confirmation.
func CanRetryReadiness(it Item) bool {
	if FollowInstructionBlock(it) != "" || it.FollowUp.Kind != "readiness" || !it.PullRequest.Draft || it.PullRequest.ReadinessKey == "" {
		return false
	}
	it.Question, it.QKind, it.Asking = "", "", nil
	if ReadinessGate(it) != nil || waitForRepairChecks(it.PullRequest) || PRHasRepairableCheckFailure(it.PullRequest) {
		return false
	}
	_, _, needsReview := followFeedback(it.PullRequest, it.FollowUp)
	return !needsReview
}

// RetryReadiness uses the ordinary queue and checks the outcome in the
// same transaction. A caller that sees false must discard the mutation.
func RetryReadiness(it *Item, now time.Time) bool {
	if !CanRetryReadiness(*it) {
		return false
	}
	it.Question, it.QKind, it.Asking = "", "", nil
	it.State = StateShipped
	f := it.FollowUp
	f.State, f.EventKey, f.Attempt = "watching", "", 0
	f.Readiness, f.Request = nil, ""
	return QueueCIFollowUp(it, now) && it.State == StateQueued && f.Kind == "readiness" && f.Attempt == 1
}
