package factory

import "time"

// PRChecksUnreadable identifies a denial from both GitHub check APIs.
const PRChecksUnreadable = "checks_unreadable"

// FollowBlockedCheckAccess owns the pause that a readable observation can release.
const FollowBlockedCheckAccess = "checks_permission"

// observeCheckAccess records one actionable permission explanation per job and
// parks only idle monitoring when neither check API is readable. CI remains
// unknown; this does not claim the repository has no checks configured.
func observeCheckAccess(it *Item, now time.Time) (handled, changed bool) {
	f, pr := it.FollowUp, it.PullRequest
	unreadable, warning := false, ""
	for _, problem := range pr.Problems {
		if problem.Area == "checks" && (problem.Code == PRChecksUnreadable || problem.Code == "access_denied") {
			warning = problem.Summary
			unreadable = problem.Code == PRChecksUnreadable
			break
		}
	}
	accessNoted := false
	if warning != "" && !f.CheckAccessNoted {
		if it.Stream == nil {
			it.Stream = &Stream{}
		}
		it.Stream.Log = append(it.Stream.Log, LogLine{At: now, Tone: "said", Text: warning})
		f.CheckAccessNoted, accessNoted = true, true
	}
	// Recover only the pause this observation owned. A person's decision,
	// active repair or publication retains control over its own state.
	if f.BlockedBy == FollowBlockedCheckAccess && !unreadable && (pr.ChecksRead || len(pr.CheckRuns) > 0) && it.State == StateNeedsYou && it.Question == f.Reason && it.Asking == nil && !it.Manual && !PausedDecision(*it) {
		f.State, f.BlockedBy = "watching", ""
		it.State = StateShipped
		it.Question, it.QKind = "", ""
		accessNoted = true
	}
	if PausedDecision(*it) {
		return true, accessNoted
	}
	if unreadable && !it.Manual && !it.Publishing && it.Asking == nil && (it.State == StateShipped || (it.State == StateNeedsYou && f.BlockedBy == FollowBlockedCheckAccess)) && (it.Question == "" || it.Question == f.Reason) {
		changed := accessNoted || f.BlockedBy != FollowBlockedCheckAccess || f.Reason != warning
		f.State, f.BlockedBy, f.Reason, f.Monitoring = "needs_you", FollowBlockedCheckAccess, warning, warning
		it.State, it.Question, it.QKind = StateNeedsYou, warning, "scope"
		i := EnsureFollowPR(it)
		it.Stream.Phases[i].State, it.Stream.Phases[i].Note = PhaseWaiting, warning
		it.Stream.Ended = now
		return true, changed
	}
	return false, accessNoted
}

// Only fresh results from the readable half of a permission-limited read can
// trigger a repair. Unread or still-running ordinary CI keeps its existing wait.
func repairablePartialChecks(pr *PullRequest) bool {
	if len(pr.CheckRuns) == 0 || !PRHasRepairableCheckFailure(pr) {
		return false
	}
	for _, problem := range pr.Problems {
		if problem.Area == "checks" && problem.Code == "access_denied" {
			return true
		}
	}
	return false
}
