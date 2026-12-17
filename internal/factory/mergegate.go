package factory

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// ── MERGING: ONE GATE, IN CODE ───────────────────────────────────────────
//
// MergeGate reports whether to offer a person review. A positive verdict alone
// never authorizes a write. Only a separate human confirmation of that job's
// repository, PR, target branch and exact head can do that (CheckReview).
//
// THE GATE FAILS CLOSED. A fact it cannot read (the pull request's head, its
// mergeability, its checks) refuses the merge and says which fact is missing.
// It never reads an unknown as a yes.
//
// The gate runs twice: on the factory when the merge is asked for, against
// the facts its last follow read, and again on the runner that carries the
// merge out, against facts it has just read from the forge. The forge is then
// handed the exact commit to merge, so a head that moves after both checks is
// refused by the forge as well.

// MergeUndo is how long a pressed Merge waits, with Undo, before it is sent.
const MergeUndo = 5 * time.Second

// Merge methods a pipeline may name. "" lets the forge's own repository
// settings choose: the first of merge, squash and rebase that it allows.
const (
	MergeMethodMerge  = "merge"
	MergeMethodSquash = "squash"
	MergeMethodRebase = "rebase"
)

// MergeMethods are the words `merge.method` reads, in the order the forge's
// repository settings are tried when the pipeline names none.
var MergeMethods = []string{MergeMethodMerge, MergeMethodSquash, MergeMethodRebase}

// MergePolicy retains older pipeline settings for compatibility. Only Method
// can affect a merge. Neither Auto nor Rules can authorize one.
type MergePolicy struct {
	Auto   bool   `json:",omitempty"`
	Method string `json:",omitempty"`
	// Rules remain readable so older files and history round-trip.
	Rules []MergeRule `json:",omitempty"`
}

// Merge states while a merge is under way. A merge that worked leaves no
// state behind: the pull request reads merged, and the job is done.
const (
	// MergeAsked is a pressed Merge inside its Undo window.
	MergeAsked = "asked"
	// MergeQueued is a merge waiting for the runner that carries it out.
	MergeQueued = "queued"
	// MergeMerging is the runner talking to the forge.
	MergeMerging = "merging"
	// MergeFailed is a merge the gate or the forge refused when it was sent.
	MergeFailed = "failed"
)

// MergeRun is one merge, from the moment it is asked for until the runner
// reports what the forge did. By names the authenticated initiator, independent
// of the account GitHub reports. Older records lack a review and cannot run.
type MergeRun struct {
	Confirmed  bool      `json:"confirmed,omitempty"`
	Repo       string    `json:"repo,omitempty"`
	PR         int       `json:"pr,omitempty"`
	BaseBranch string    `json:"base_branch,omitempty"`
	State      string    `json:"state"`
	By         string    `json:"by,omitempty"`
	Auto       bool      `json:"auto,omitempty"`
	Rule       string    `json:"rule,omitempty"`
	Commit     string    `json:"commit,omitempty"`
	Method     string    `json:"method,omitempty"`
	At         time.Time `json:"at"`
	UndoUntil  time.Time `json:"undo_until,omitempty"`
	Why        string    `json:"why,omitempty"`
	// RuleName is the pipeline's named merge rule that let an automatic
	// merge through ([MergeRule]); empty for a person's merge, and for an
	// auto-merge in a pipeline that names no rules.
	RuleName string `json:"rule_name,omitempty"`
}

// WithdrawMerge cancels a confirmation during Undo or before pickup.
// A running lease can already have the merge while it still says queued.
// Keep the original review to verify the runner's result.
func (it *Item) WithdrawMerge() {
	m := it.Merging
	if m != nil && (m.State == MergeAsked || m.State == MergeQueued && it.State == StateQueued) {
		it.Merging = nil
	}
}

// MergeRefusal is a decision conflict. A worker must surface it instead of
// treating it as a transient error while waiting for permission to write.
type MergeRefusal string

func (why MergeRefusal) Error() string { return string(why) }

// Recheck repeats both review and policy checks at every handoff. Exclude
// this same attempt when checking for a competing merge.
func (m *MergeRun) Recheck(it Item, commit string) error {
	if err := m.CheckReview(it, commit); err != nil {
		return err
	}
	it.Merging = nil
	// The lease marks a job running while its runner carries the merge.
	carrying := m.State == MergeQueued || m.State == MergeMerging
	if v := mergeGate(it, MergeAsk{By: m.By}, carrying); !v.OK {
		return MergeRefusal(v.Why)
	}
	return nil
}

// CheckReview binds a queued or executing merge to the original human decision.
// Re-run it against the latest read before writing, including on older jobs.
func (m *MergeRun) CheckReview(it Item, commit string) error {
	if m == nil || m.Auto || !m.Confirmed || NormalizeHandle(m.By) == "" || m.At.IsZero() {
		return MergeRefusal(MergeReviewRequired)
	}
	if person := it.Person(); person != "" && person != NormalizeHandle(m.By) {
		return MergeRefusal("the job's assignee changed. Review the pull request again before merging")
	}
	pr := it.PullRequest
	if pr == nil || m.PR <= 0 || m.PR != pr.Number || m.Repo == "" || !strings.EqualFold(m.Repo, RepoOf(it)) || strings.TrimSpace(m.BaseBranch) == "" || m.BaseBranch != pr.BaseBranch {
		return MergeRefusal("review the repository, pull request and target branch again before merging")
	}
	if !ValidCommit(commit) || commit != m.Commit || commit != pr.HeadSHA || commit != it.HeadCommit {
		return MergeRefusal("the pull request has commits you did not approve")
	}
	return nil
}

// Target is the reviewed identity recorded with the initiating action and result.
func (m MergeRun) Target() string {
	return fmt.Sprintf("%s PR #%d into %s at %s", m.Repo, m.PR, m.BaseBranch, m.Commit)
}

// ValidCommit rejects short hashes, even if the stored head is also short.
func ValidCommit(commit string) bool {
	if len(commit) != 40 && len(commit) != 64 {
		return false
	}
	_, err := hex.DecodeString(commit)
	return err == nil && commit == strings.ToLower(commit)
}

const MergeReviewRequired = "Review the pull request and confirm the merge on the job page."

// MergeAsk is a request to check availability. Legacy automatic requests
// always fail, even on jobs with a pinned auto-merge policy.
type MergeAsk struct {
	By   string
	Auto bool
	// Older clients may still pass House. It cannot enable automatic merging.
	House *MergeConditions
}

// MergeVerdict is the gate's answer. Rule names what allowed the merge, and Why
// what refused it, each in the words Activity and the job's header show.
type MergeVerdict struct {
	OK     bool
	Rule   string
	Why    string
	Commit string
	// RuleName is the named merge rule that let an automatic merge through.
	RuleName string
}

func refuseMerge(why string) MergeVerdict { return MergeVerdict{Why: why} }

// Follower is a source that can read one of its items' pull requests again,
// fresh. The runner carrying a merge out reads the forge through it right
// before the gate's second check, so that check never runs on a stale read.
type Follower interface {
	Follow(ctx context.Context, it Item) (PullRequest, error)
}

// MergeOffered is the merge gate as the job page reads it for the person
// looking at it: the Merge card is offered when it passes, and its Why is
// what the page says otherwise. EVERY READER OF "IS MERGE OFFERED?" ASKS HERE
// (the job page's merge block, the manager's status, the manager's press), so
// the manager can never say merge is not offered while the page offers it.
func MergeOffered(it Item) MergeVerdict {
	return MergeGate(it, MergeAsk{By: "you"})
}

// MergeGate decides whether the job's pull request may be merged now. It reads
// only the job; the caller is responsible for the facts being fresh enough
// for the moment it asks.
func MergeGate(it Item, ask MergeAsk) MergeVerdict {
	return mergeGate(it, ask, false)
}

func mergeGate(it Item, ask MergeAsk, carrying bool) MergeVerdict {
	pr := it.PullRequest
	switch {
	case it.Kind == KindPR:
		// CODEAF NEVER MERGES SOMEONE ELSE'S PULL REQUEST. A pull request job
		// reviews another person's change; merging it is theirs to do.
		return refuseMerge("codeaf merges only pull requests it opened")
	case pr == nil || pr.Number <= 0 || it.Publish != "pr":
		return refuseMerge("this job has opened no pull request")
	case it.DoneHow == "closed_locally":
		return refuseMerge("this job is closed locally; Reopen before merging")
	case it.DoneHow == "dropped":
		return refuseMerge("this job was dropped")
	case pr.State == PRMerged:
		return refuseMerge("already merged")
	case pr.State == PRClosed:
		return refuseMerge("the pull request is closed")
	case pr.State != PROpen:
		return refuseMerge("cannot read whether the pull request is open")
	case PRChangesNothing(pr):
		// AN EMPTY PULL REQUEST HAS NOTHING TO MERGE: merging it would put
		// nothing on the base branch and call the job shipped.
		return refuseMerge("the pull request changes no files")
	}
	if PausedDecision(it) {
		return refuseMerge(DecisionPauseWords)
	}
	if m := it.Merging; m != nil && (m.State == MergeAsked || m.State == MergeQueued || m.State == MergeMerging) {
		return refuseMerge("a merge is already on its way")
	}
	if ask.Auto {
		return refuseMerge(MergeReviewRequired)
	}
	if NormalizeHandle(ask.By) == "" {
		return refuseMerge("a merge needs the person who pressed it")
	}
	if it.FollowUp != nil && (it.FollowUp.State == "queued" || it.FollowUp.State == "running" || it.FollowUp.State == "waiting_approval" || it.FollowUp.State == "needs_you") {
		return refuseMerge("CI follow-up must finish and its checked changes must be approved")
	}
	switch {
	case StoppedByPerson(it):
		return refuseMerge(PersonStopReason)
	case it.Manual:
		return refuseMerge("Resume the pipeline before merging this pull request")
	case it.State != StateShipped && !(carrying && it.State == StateRunning):
		return refuseMerge("Finish the current work before merging this pull request")
	}
	approved := strings.TrimSpace(it.HeadCommit)
	head := strings.TrimSpace(pr.HeadSHA)
	switch {
	case approved == "":
		return refuseMerge("no approved commit is recorded for this job")
	case head == "":
		return refuseMerge("cannot read the pull request's head commit")
	case !strings.EqualFold(head, approved):
		// THE APPROVED CODE IS EXACTLY WHAT MERGES. A push after the proof was
		// approved needs the proof approved again.
		return refuseMerge("the pull request has commits you did not approve")
	}
	if pr.Draft {
		return refuseMerge("the pull request is a draft: " + DraftWhy(it))
	}
	switch pr.Mergeable {
	case MergeableNo:
		return refuseMerge("the pull request has conflicts")
	case MergeableYes:
	default:
		return refuseMerge("the forge has not said whether it can merge yet")
	}
	if !pr.ChecksRead {
		return refuseMerge("cannot read the pull request's checks")
	}
	if n := pr.Checks.Failed; n > 0 {
		return refuseMerge(plural(n, "check is", "checks are") + " failing")
	}
	if n := pr.Checks.Pending; n > 0 {
		return refuseMerge(plural(n, "check is", "checks are") + " still running")
	}
	if !pr.ReviewsRead {
		return refuseMerge("cannot read the pull request's reviews")
	}
	switch {
	case pr.ReviewDecision == "changes_requested":
		return refuseMerge("a reviewer asked for changes")
	case pr.Required > 0 && pr.ReviewDecision != "approved":
		return refuseMerge("the branch needs " + plural(pr.Required, "approving review", "approving reviews"))
	}
	return MergeVerdict{OK: true, Commit: head, Rule: "confirmed by @" + NormalizeHandle(ask.By)}
}

// holds says why the factory's merge conditions hold an automatic merge of
// pr, or "" when they let it through (or say nothing).
func (c *MergeConditions) holds(pr *PullRequest) string {
	if c == nil {
		return ""
	}
	const rules = "the factory's rules: auto-merge "
	if c.Off {
		return "the factory's rules keep auto-merge off"
	}
	if c.Approvals > 0 {
		latest := map[string]PRReview{}
		for _, r := range pr.Reviews {
			who := NormalizeHandle(r.By)
			if was, ok := latest[who]; who != "" && (!ok || !r.At.Before(was.At)) {
				latest[who] = r
			}
		}
		n := 0
		for _, r := range latest {
			if strings.EqualFold(r.State, "approved") && !r.Untrusted {
				n++
			}
		}
		if n < c.Approvals {
			return fmt.Sprintf("%swaits for %s; %d so far", rules, plural(c.Approvals, "approving review", "approving reviews"), n)
		}
	}
	if c.Checks > 0 && pr.Checks.Passed < c.Checks {
		return fmt.Sprintf("%swaits for %s; %d so far", rules, plural(c.Checks, "passing check", "passing checks"), pr.Checks.Passed)
	}
	if c.MaxFiles > 0 {
		if pr.FilesHead == "" || !strings.EqualFold(pr.FilesHead, pr.HeadSHA) {
			return rules + "waits for the changed files to be read"
		}
		if n := max(pr.FilesTotal, len(pr.Files)); n > c.MaxFiles {
			return fmt.Sprintf("%stakes at most %s; this changes %d", rules, plural(c.MaxFiles, "changed file", "changed files"), n)
		}
	}
	return ""
}

// MergeMerged is a runner's report that the forge merged the pull request.
// It is never stored as a job's state: the factory clears the merge when it
// reads the report, and the pull request reads merged.
const MergeMerged = "merged"

// MergeReport is what the runner carrying a merge out says it did: merging
// (it has begun), merged (SHA is the merge commit) or failed (Why says what
// refused it). PR is the pull request as the runner last read it.
type MergeReport struct {
	State string
	SHA   string
	Why   string
	PR    *PullRequest
}

// Mergeable words a pull request carries. "" is not yet known.
const (
	MergeableYes = "yes"
	MergeableNo  = "no"
)

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
