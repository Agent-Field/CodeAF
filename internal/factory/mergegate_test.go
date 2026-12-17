package factory

import (
	"strings"
	"testing"
	"time"
)

const mergeHead = "1111111111111111111111111111111111111111"

// mergeable is a job whose pull request every rule lets through, so each
// case below changes exactly one fact.
func mergeable() Item {
	return Item{
		Kind: KindIssue, State: StateShipped, Publish: "pr", HeadCommit: mergeHead,
		Proof:       []Claim{{Text: "delay never exceeds 30s", OK: true, Evidence: "test"}},
		MergePolicy: &MergePolicy{Auto: true},
		PullRequest: &PullRequest{
			Number: 7, URL: "https://github.com/acme/api/pull/7", State: PROpen,
			HeadSHA: mergeHead, Mergeable: MergeableYes,
			ChecksRead: true, Checks: PRChecks{Passed: 3},
			ReviewsRead: true,
		},
	}
}

func TestMergeGateLetsAPersonMergeACleanPullRequest(t *testing.T) {
	v := MergeGate(mergeable(), MergeAsk{By: "@Jm"})
	if !v.OK || v.Commit != mergeHead || v.Rule != "confirmed by @jm" {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestMergeGateAlwaysRejectsAutoEvenWhenEveryFactHolds(t *testing.T) {
	for _, ask := range []MergeAsk{{Auto: true}, {Auto: true, By: "owner"}} {
		if v := MergeGate(mergeable(), ask); v.OK || v.Why != MergeReviewRequired {
			t.Fatalf("verdict = %+v", v)
		}
	}
}

// THE GATE NEVER MERGES WHEN AUTO-MERGE IS OFF. Every road to off — no
// pinned policy, a policy that says off — refuses the automatic merge, while
// a person can still press Merge on the same job.
func TestMergeGateNeverAutoMergesWhenAutoMergeIsOff(t *testing.T) {
	for name, policy := range map[string]*MergePolicy{
		"no policy pinned": nil,
		"policy says off":  {Auto: false, Method: MergeMethodSquash},
	} {
		it := mergeable()
		it.MergePolicy = policy
		if v := MergeGate(it, MergeAsk{Auto: true}); v.OK || v.Why != MergeReviewRequired {
			t.Fatalf("%s: auto verdict = %+v", name, v)
		}
		if v := MergeGate(it, MergeAsk{By: "jm"}); !v.OK {
			t.Fatalf("%s: a person's merge was refused: %+v", name, v)
		}
	}
}

func TestMergeGateRefusesEveryUnsafeOrUnknownFact(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Item)
		ask    MergeAsk
		why    string
	}{
		{"someone else's pull request", func(it *Item) { it.Kind = KindPR }, MergeAsk{By: "jm"}, "codeaf merges only pull requests it opened"},
		{"nothing published", func(it *Item) { it.PullRequest = nil }, MergeAsk{By: "jm"}, "this job has opened no pull request"},
		{"published a comment", func(it *Item) { it.Publish = "comment" }, MergeAsk{By: "jm"}, "this job has opened no pull request"},
		{"dropped", func(it *Item) { it.DoneHow = "dropped" }, MergeAsk{By: "jm"}, "this job was dropped"},
		{"already merged", func(it *Item) { it.PullRequest.State = PRMerged }, MergeAsk{By: "jm"}, "already merged"},
		{"closed", func(it *Item) { it.PullRequest.State = PRClosed }, MergeAsk{By: "jm"}, "the pull request is closed"},
		{"state unread", func(it *Item) { it.PullRequest.State = "" }, MergeAsk{By: "jm"}, "cannot read whether the pull request is open"},
		{"a merge on its way", func(it *Item) { it.Merging = &MergeRun{State: MergeMerging} }, MergeAsk{By: "jm"}, "a merge is already on its way"},
		{"nobody pressed", func(*Item) {}, MergeAsk{}, "a merge needs the person who pressed it"},
		{"no approved commit", func(it *Item) { it.HeadCommit = "" }, MergeAsk{By: "jm"}, "no approved commit is recorded for this job"},
		{"head unread", func(it *Item) { it.PullRequest.HeadSHA = "" }, MergeAsk{By: "jm"}, "cannot read the pull request's head commit"},
		{"head moved", func(it *Item) { it.PullRequest.HeadSHA = strings.Repeat("2", 40) }, MergeAsk{By: "jm"}, "the pull request has commits you did not approve"},
		{"draft", func(it *Item) { it.PullRequest.Draft = true }, MergeAsk{By: "jm"}, "the pull request is a draft: the final readiness review marks it ready, and that review waits because current-head CI must pass with no pending checks"},
		{"conflict", func(it *Item) { it.PullRequest.Mergeable = MergeableNo }, MergeAsk{By: "jm"}, "the pull request has conflicts"},
		{"mergeability unknown", func(it *Item) { it.PullRequest.Mergeable = "" }, MergeAsk{By: "jm"}, "the forge has not said whether it can merge yet"},
		{"checks unread", func(it *Item) { it.PullRequest.ChecksRead = false }, MergeAsk{By: "jm"}, "cannot read the pull request's checks"},
		{"a check failing", func(it *Item) { it.PullRequest.Checks.Failed = 1 }, MergeAsk{By: "jm"}, "1 check is failing"},
		{"checks running", func(it *Item) { it.PullRequest.Checks.Pending = 2 }, MergeAsk{By: "jm"}, "2 checks are still running"},
		{"auto with no checks", func(it *Item) { it.PullRequest.Checks = PRChecks{} }, MergeAsk{Auto: true}, MergeReviewRequired},
		{"reviews unread", func(it *Item) { it.PullRequest.ReviewsRead = false }, MergeAsk{By: "jm"}, "cannot read the pull request's reviews"},
		{"changes requested", func(it *Item) { it.PullRequest.ReviewDecision = "changes_requested" }, MergeAsk{By: "jm"}, "a reviewer asked for changes"},
		{"reviews required", func(it *Item) { it.PullRequest.Required = 2; it.PullRequest.ReviewDecision = "review_required" }, MergeAsk{By: "jm"}, "the branch needs 2 approving reviews"},
		{"auto with an unproven claim", func(it *Item) { it.Proof = append(it.Proof, Claim{Text: "no regressions"}) }, MergeAsk{Auto: true}, MergeReviewRequired},
		{"auto with no claims", func(it *Item) { it.Proof = nil }, MergeAsk{Auto: true}, MergeReviewRequired},
	} {
		it := mergeable()
		tc.change(&it)
		v := MergeGate(it, tc.ask)
		if v.OK || v.Why != tc.why || v.Commit != "" {
			t.Errorf("%s: verdict = %+v, want refusal %q", tc.name, v, tc.why)
		}
	}
}

// A person may merge a repository with no checks, which they can see; a
// failed earlier merge does not block asking again.
func TestMergeGateLetsAPersonMergeWithoutChecksOrAfterAFailedTry(t *testing.T) {
	it := mergeable()
	it.PullRequest.Checks = PRChecks{}
	it.Merging = &MergeRun{State: MergeFailed, Why: "the forge refused"}
	if v := MergeGate(it, MergeAsk{By: "jm"}); !v.OK {
		t.Fatalf("verdict = %+v", v)
	}
}

// The same job always gets the same answer: the gate reads nothing but it.
func TestMergeGateIsDeterministic(t *testing.T) {
	it := mergeable()
	it.PullRequest.Checks.Pending = 1
	first := MergeGate(it, MergeAsk{Auto: true})
	for i := 0; i < 50; i++ {
		if got := MergeGate(it, MergeAsk{Auto: true}); got != first {
			t.Fatalf("run %d = %+v, first = %+v", i, got, first)
		}
	}
}

// A DRAFT'S REFUSAL SAYS WHY IT IS STILL A DRAFT AND WHAT WILL MOVE IT: the
// readiness review marks it ready, and the refusal names what that review is
// waiting on, or that it has passed and the ready mark is next.
func TestMergeGateSaysWhyAPullRequestIsStillADraft(t *testing.T) {
	waiting := mergeable()
	waiting.PullRequest.Draft, waiting.Cap = true, 10
	waiting.PullRequest.Checks = PRChecks{Pending: 1}
	waiting.PullRequest.ChecksRead = true
	settling := mergeable()
	settling.PullRequest.Draft, settling.Cap = true, 10
	settling.PullRequest.Checks, settling.PullRequest.NoWorkflows = PRChecks{}, true
	reviewed := mergeable()
	reviewed.PullRequest.Draft = true
	reviewed.FollowUp = &PRFollowUp{Kind: "readiness", State: "ready_approval", Readiness: &PRReadiness{Key: "k", State: "reviewed"}}
	for name, tc := range map[string]struct {
		it   Item
		want []string
	}{
		"checks pending": {waiting, []string{"the pull request is a draft", "final readiness review marks it ready", "current-head CI must pass"}},
		"no checks yet":  {settling, []string{"the pull request is a draft", "no GitHub checks are configured"}},
		"reviewed":       {reviewed, []string{"the pull request is a draft", "final readiness review passed", "marked ready for review next"}},
	} {
		v := MergeGate(tc.it, MergeAsk{By: "jm"})
		for _, want := range tc.want {
			if v.OK || !strings.Contains(v.Why, want) {
				t.Errorf("%s: refusal %q does not say %q", name, v.Why, want)
			}
		}
	}
}

// THE FACTORY'S MERGE CONDITIONS ONLY TIGHTEN AUTO-MERGE. Each condition
// holds an automatic merge the pipeline would make, says why in words, and
// never touches a person's press.
func TestHouseMergeConditionsOnlyTightenAutoMerge(t *testing.T) {
	small := func() Item {
		it := mergeable()
		it.PullRequest.FilesHead, it.PullRequest.FilesTotal = mergeHead, 4
		it.PullRequest.Reviews = []PRReview{{By: "mei", State: "approved"}, {By: "ola", State: "approved"}}
		return it
	}
	for name, c := range map[string]struct {
		cond MergeConditions
		it   func() Item
		why  string
	}{
		"off":       {MergeConditions{Off: true}, small, "the factory's rules keep auto-merge off"},
		"approvals": {MergeConditions{Approvals: 3}, small, "the factory's rules: auto-merge waits for 3 approving reviews; 2 so far"},
		"untrusted review": {MergeConditions{Approvals: 1}, func() Item {
			it := small()
			it.PullRequest.Reviews = []PRReview{{By: "x", State: "approved", Untrusted: true}}
			return it
		}, "the factory's rules: auto-merge waits for 1 approving review; 0 so far"},
		"checks":         {MergeConditions{Checks: 4}, small, "the factory's rules: auto-merge waits for 4 passing checks; 3 so far"},
		"too many files": {MergeConditions{MaxFiles: 3}, small, "the factory's rules: auto-merge takes at most 3 changed files; this changes 4"},
		"files unread":   {MergeConditions{MaxFiles: 10}, mergeable, "the factory's rules: auto-merge waits for the changed files to be read"},
	} {
		cond := c.cond
		if why := cond.holds(c.it().PullRequest); why != c.why {
			t.Fatalf("%s: legacy condition = %s", name, why)
		}
		if v := MergeGate(c.it(), MergeAsk{By: "jm", House: &cond}); !v.OK {
			t.Fatalf("%s: a person's merge was refused: %+v", name, v)
		}
	}
	met := MergeConditions{Approvals: 2, Checks: 3, MaxFiles: 4}
	if v := MergeGate(small(), MergeAsk{Auto: true, House: &met}); v.OK {
		t.Fatalf("conditions met, auto verdict = %+v", v)
	}
}

func TestMergeGateAllowsRunningOnlyForAnExecutingMerge(t *testing.T) {
	it := mergeable()
	it.Repo = "acme/api"
	it.PullRequest.BaseBranch = "main"
	m := MergeRun{Confirmed: true, At: time.Now(), By: "owner", Repo: it.Repo, PR: it.PullRequest.Number, BaseBranch: "main", Commit: mergeHead, State: MergeAsked}
	it.State = StateRunning
	if MergeOffered(it).OK || m.Recheck(it, mergeHead) == nil {
		t.Fatal("allowed a new confirmation or dispatch on a running job")
	}
	for _, state := range []string{MergeQueued, MergeMerging} {
		m.State = state
		if err := m.Recheck(it, mergeHead); err != nil {
			t.Fatalf("runner recheck of %s merge: %v", state, err)
		}
	}
	it.State = StateShipped
	it.Manual = true
	if MergeOffered(it).OK || m.Recheck(it, mergeHead) == nil {
		t.Fatal("allowed a merge after take over")
	}
	it.Manual = false
	MarkPersonStopped(&it)
	if MergeOffered(it).OK || m.Recheck(it, mergeHead) == nil {
		t.Fatal("allowed a merge after stop")
	}
}

func TestWithdrawMergeKeepsTheReviewForAnOutstandingResult(t *testing.T) {
	for _, state := range []string{MergeQueued, MergeMerging, MergeFailed, MergeMerged} {
		m := MergeRun{State: state, Confirmed: true, Commit: mergeHead}
		want := m
		it := Item{State: StateRunning, Merging: &m}
		it.WithdrawMerge()
		if it.Merging == nil || *it.Merging != want {
			t.Errorf("lost the runner's %s merge: %+v", state, it.Merging)
		}
	}
	it := Item{State: StateQueued, Merging: &MergeRun{State: MergeQueued}}
	it.WithdrawMerge()
	if it.Merging != nil {
		t.Fatal("an unclaimed merge survived withdrawal")
	}
}
