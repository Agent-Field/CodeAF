package api

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestNeedsYouKindsContractTwo(t *testing.T) {
	want := []string{
		"approve_start", "approve_plan", "approve_step", "approve_proof", "question", "budget", "out_of_rounds", "publish_failed", "runner_offline", "failed", "changes_requested", "conflict",
	}
	if !reflect.DeepEqual(factory.NeedsYouKinds, want) {
		t.Fatalf("kinds = %v", factory.NeedsYouKinds)
	}
	seen := map[string]bool{}
	for _, kind := range factory.NeedsYouKinds {
		if seen[kind] {
			t.Fatalf("duplicate kind %s", kind)
		}
		seen[kind] = true
	}
}

func TestNeedsYouKindsQuestionsAndWhoMayAnswer(t *testing.T) {
	when := time.Date(2026, 10, 11, 12, 0, 0, 0, time.UTC)
	step := &factory.Stream{Cur: 0, Phases: []factory.Phase{{Name: "review", At: when}}}
	cases := []struct {
		name string
		item factory.Item
		kind string
		who  string
		form string
	}{
		{"plan", factory.Item{ID: 1, State: factory.StateNeedsYou, Question: "ready?", QKind: factory.QKindApprove, Changed: when}, factory.NeedsApprovePlan, factory.WhoJobPerson, ""},
		{"proof", factory.Item{ID: 2, State: factory.StateLanded, Changed: when, Stream: &factory.Stream{Ended: when}}, factory.NeedsApproveProof, factory.WhoJobPerson, ""},
		{"publish", factory.Item{ID: 3, State: factory.StateLanded, PublishError: "protected", Changed: when}, factory.NeedsPublishFailed, factory.WhoJobPerson, ""},
		{"cap", factory.Item{ID: 4, State: factory.StateNeedsYou, Question: "budget?", QKind: "cap", Cap: 5, Starter: "raj", Changed: when, Stream: &factory.Stream{Spent: 5, Cur: 0, Phases: []factory.Phase{{Name: "write"}}}}, factory.NeedsSpendingLimit, factory.WhoJobPerson, ""},
		// A repo, team or organization monthly cap is a real question on needs_you,
		// kind spend_cap, so the desk answers its own id and not the bare q<number>.
		{"spend_cap", factory.Item{ID: 7, State: factory.StateNeedsYou, Question: "The repository acme/api has reached its monthly Factory cap of $50.00, so its jobs are paused." + factory.SpendCapAsk, QKind: factory.QKindSpendCap, Cap: 5, Starter: "raj", Changed: when, Stream: &factory.Stream{Spent: 1, Cur: 0, Phases: []factory.Phase{{Name: "build"}}}}, factory.NeedsSpendingLimit, factory.WhoJobPerson, factory.QKindSpendCap},
		{"rounds", factory.Item{ID: 5, State: factory.StateNeedsYou, Question: "try once more, send it back, or cancel the job?", QKind: factory.QKindOutOfAttempts, Starter: "raj", Stream: step}, factory.NeedsOutOfAttempts, factory.WhoJobPerson, factory.AskOptions},
		{"step", factory.Item{ID: 6, State: factory.StateNeedsYou, Question: "which file?", QKind: factory.QKindStep, Stream: step}, factory.NeedsQuestion, factory.WhoAnyoneWithRepo, factory.QKindStep},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			j := FromItem(tc.item)
			if j.NeedsYou == nil || j.NeedsYou.Kind != tc.kind || j.NeedsYou.WhoCanAnswer != tc.who {
				t.Fatalf("needs_you = %+v", j.NeedsYou)
			}
			if tc.form == "" {
				if j.NeedsYou.Question != nil {
					t.Fatalf("question = %+v", j.NeedsYou.Question)
				}
				return
			}
			q := j.NeedsYou.Question
			if q == nil || !strings.HasPrefix(q.ID, "q"+itoa(tc.item.ID)+".") || q.Kind != tc.form || q.WhoCanAnswer != tc.who || q.Text == "" {
				t.Fatalf("question = %+v", q)
			}
		})
	}
}

// A STEP'S OPEN QUESTION RIDES ON NEEDS_YOU UNDER A PULL REQUEST'S KIND. Job
// 31 (2026-11-17): Follow PR waited on its out-of-rounds question while the
// open pull request conflicted with dev. The kind stays conflict (the queue
// groups by it), and needs_you carries the question with its options and the
// step Send back reruns. With no open question a conflict stays bare.
func TestAnOpenStepQuestionRidesOnAPullRequestsNeedsYou(t *testing.T) {
	job31 := func() factory.Item {
		return factory.Item{ID: 31, State: factory.StateNeedsYou, Autonomy: factory.AutonomyAuto, Starter: "zeropoint95", Publish: "pr",
			Question: "followpr is not proven after 3 rounds: 1 finding · try again, send it back, or stop the job?", QKind: factory.QKindOutOfAttempts,
			Asking:      &factory.Asked{Stage: factory.FollowPRStep, Question: "followpr is not proven after 3 rounds: 1 finding · try again, send it back, or stop the job?"},
			PullRequest: &factory.PullRequest{Number: 2587, State: factory.PROpen, Conflict: true, Mergeable: factory.MergeableNo, HeadSHA: "abb64e5b71a7c4a5caf32d71cbc2f900509fa534", ChecksRead: true, ReviewsRead: true, Checks: factory.PRChecks{Passed: 7}},
			FollowUp:    &factory.PRFollowUp{Kind: "pr", State: "running", Attempt: 2, Limit: 3},
			Stream: &factory.Stream{Cur: 6, Phases: []factory.Phase{
				{Name: "plan", Kind: factory.StageChat, State: factory.PhaseDone},
				{Name: "approve", Kind: factory.StageGate, State: factory.PhaseDone},
				{Name: "write", Kind: factory.StageChat, State: factory.PhaseDone},
				{Name: "test", Kind: factory.StageChat, State: factory.PhaseDone},
				{Name: "review", Kind: factory.StageChat, State: factory.PhaseDone},
				{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone},
				{Name: factory.FollowPRStep, Kind: factory.StageChat, State: factory.PhaseWaiting, Round: 3},
			}}}
	}
	for name, change := range map[string]func(*factory.Item){
		"conflict": func(*factory.Item) {},
		"changes requested": func(it *factory.Item) {
			it.PullRequest.Conflict, it.PullRequest.ReviewDecision = false, "changes_requested"
		},
	} {
		it := job31()
		change(&it)
		ny := FromItem(it).NeedsYou
		want := factory.NeedsConflict
		if name == "changes requested" {
			want = factory.NeedsChangesRequested
		}
		if ny == nil || ny.Kind != want {
			t.Fatalf("%s: needs_you = %+v", name, ny)
		}
		q := ny.Question
		if q == nil || q.Text != it.Question || q.Kind != factory.AskOptions || q.FromStep != factory.FollowPRStep || !reflect.DeepEqual(q.Options, factory.OutOfAttemptOptions) {
			t.Fatalf("%s: the step's question did not ride on needs_you: %+v", name, q)
		}
		if ny.BackTo != "proof" {
			t.Fatalf("%s: back_to = %q, want proof", name, ny.BackTo)
		}
		// THE JOB'S PERSON CAN ANSWER IT; NO ONE ELSE (review 4): the answer
		// door takes only the job's person under a pull request's wait.
		if c := CanFor(it, "zeropoint95"); !c.Answer {
			t.Fatalf("%s: the job's person cannot answer: %+v", name, c)
		}
		if c := CanFor(it, "someone-else"); c.Answer || c.AcceptStep {
			t.Fatalf("%s: another person may answer: %+v", name, c)
		}
	}

	// A STEP'S FREE QUESTION UNDER A CONFLICT says only the job's person answers.
	free := job31()
	free.QKind = factory.QKindStep
	if ny := FromItem(free).NeedsYou; ny == nil || ny.Question == nil || ny.Question.WhoCanAnswer != factory.WhoJobPerson {
		t.Fatalf("a free step question under a conflict = %+v", ny)
	}
	if c := CanFor(free, "zeropoint95"); !c.Answer {
		t.Fatalf("the job's person cannot answer a free question under a conflict: %+v", c)
	}

	// A BARE CONFLICT, NO QUESTION OPEN, IS UNCHANGED.
	bare := job31()
	bare.Question, bare.QKind, bare.Asking = "", "", nil
	if ny := FromItem(bare).NeedsYou; ny == nil || ny.Kind != factory.NeedsConflict || ny.Question != nil || ny.BackTo != "" {
		t.Fatalf("a bare conflict = %+v", ny)
	}
	// AN APPROVAL IS NOT A STEP'S QUESTION: it does not ride on a conflict.
	plan := job31()
	plan.QKind, plan.Question, plan.Asking = factory.QKindApprove, "ready?", nil
	if ny := FromItem(plan).NeedsYou; ny == nil || ny.Kind != factory.NeedsConflict || ny.Question != nil {
		t.Fatalf("an approval rode on a conflict: %+v", ny)
	}
}

// A STUCK STEP NAMES WHERE IT COULD BE SENT BACK TO, and only a finished
// step that is not a gate: the first step names none.
func TestAStuckStepNamesTheStepItCanBeSentBackTo(t *testing.T) {
	stuck := func(cur int, phases ...factory.Phase) factory.Item {
		return factory.Item{ID: 7, State: factory.StateNeedsYou, Question: "review is not clean: 1 finding · try again, send it back, or stop the job?", QKind: factory.QKindOutOfAttempts, Stream: &factory.Stream{Cur: cur, Phases: phases}}
	}
	plan := factory.Phase{Name: "plan", Kind: factory.StageChat, State: factory.PhaseDone}
	gate := factory.Phase{Name: "approve", Kind: factory.StageGate, State: factory.PhaseDone}
	review := factory.Phase{Name: "review", Kind: factory.StageChat, State: factory.PhaseWaiting}
	if j := FromItem(stuck(2, plan, gate, review)); j.NeedsYou == nil || j.NeedsYou.BackTo != "plan" {
		t.Fatalf("needs_you = %+v", j.NeedsYou)
	}
	first := review
	first.Name = "plan"
	if j := FromItem(stuck(0, first)); j.NeedsYou == nil || j.NeedsYou.BackTo != "" {
		t.Fatalf("the first step named a step to go back to: %+v", j.NeedsYou)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestSpendingLimitIsTheNextAllowedBudget(t *testing.T) {
	j := FromItem(factory.Item{
		ID: 4, State: factory.StateNeedsYou, Question: "budget of $5 reached", QKind: "cap", Cap: 5, Starter: "raj",
		Stream: &factory.Stream{Spent: 5, Cur: 0, Phases: []factory.Phase{{Name: "write"}}},
	})
	if j.SpendingLimit == nil || j.SpendingLimit.Limit != 5 || j.SpendingLimit.Spent != 5 || j.SpendingLimit.NextLimit != 10 || j.SpendingLimit.Currency != "USD" {
		t.Fatalf("spending = %+v", j.SpendingLimit)
	}
	if j.NeedsYou == nil || j.NeedsYou.Kind != factory.NeedsSpendingLimit || j.NeedsYou.Question != nil {
		t.Fatalf("needs_you = %+v", j.NeedsYou)
	}
	if len(j.Questions) != 1 || j.Questions[0].Kind != "cap" || j.Questions[0].NextLimit != 10 {
		t.Fatalf("legacy cap question = %+v", j.Questions)
	}
}

func TestOutOfAttemptsIsAQuestionAndFailureIsNot(t *testing.T) {
	rounds := FromItem(factory.Item{
		ID: 5, State: factory.StateNeedsYou, Starter: "@Raj",
		Question: "review is not clean after 2 rounds: 2 findings · try once more, send it back, or cancel the job?",
		QKind:    factory.QKindOutOfAttempts,
		Stream:   &factory.Stream{Cur: 0, Phases: []factory.Phase{{Name: "review"}}},
	})
	q := rounds.NeedsYou.Question
	if q == nil || q.Kind != "options" || q.Asks != "raj" || q.FromStep != "review" || q.WhoCanAnswer != factory.WhoJobPerson {
		t.Fatalf("rounds question = %+v", q)
	}
	if !reflect.DeepEqual(q.Options, []string{"try_once_more", "send_back", "cancel_job"}) {
		t.Fatalf("options = %v", q.Options)
	}
	when := time.Date(2026, 10, 11, 15, 0, 0, 0, time.UTC)
	failed := FromItem(factory.Item{
		ID: 8, State: factory.StateNew,
		Failure: &factory.Failure{Step: "write", Code: factory.CodeToolError, Detail: "the worktree is gone", Attempts: 2, Machine: "box", Next: factory.FailureStopped, At: when},
		Stream: &factory.Stream{Cur: 0, Phases: []factory.Phase{{
			Name: "write", State: factory.PhaseFailed, Round: 2,
			Rounds:  []factory.RoundLine{{Round: 1, Summary: "2 findings", At: when}, {Round: 2, Summary: "still red", At: when}},
			Failure: &factory.Failure{Step: "write", Code: factory.CodeToolError, Detail: "the worktree is gone", Attempts: 2, Machine: "box", Next: factory.FailureStopped, At: when},
		}}},
	})
	failed.Can = CanFor(factory.Item{Assignee: "sam"}, "mei")
	if failed.NeedsYou == nil || failed.NeedsYou.Kind != factory.NeedsFailed || failed.NeedsYou.Question != nil || len(failed.Questions) != 0 {
		t.Fatalf("a failure became a question: %+v %+v", failed.NeedsYou, failed.Questions)
	}
	if failed.Failure == nil || failed.Failure.Code != factory.CodeToolError || failed.Failure.Next != factory.FailureStopped || failed.Failure.Attempts != 2 || failed.Failure.Machine != "box" || !failed.Failure.At.Equal(when) {
		t.Fatalf("failure = %+v", failed.Failure)
	}
	if len(failed.Steps) == 0 || len(failed.Steps[0].Rounds) != 2 || failed.Steps[0].Rounds[1].Summary != "still red" || failed.Steps[0].Failure == nil || failed.Steps[0].Failure.Attempts != 2 {
		t.Fatalf("step failure = %+v", failed.Steps)
	}
	if failed.Can.Approve || failed.Can.Answer || !failed.Can.Reply || failed.Can.AssignToMe {
		t.Fatalf("can = %+v", failed.Can)
	}
	back := ToItem(failed)
	if back.Failure == nil || back.Failure.Detail != "the worktree is gone" || back.Failure.Step != "write" || back.Failure.Attempts != 2 || back.Failure.Machine != "box" {
		t.Fatalf("failure round trip = %+v", back.Failure)
	}
	if back.Stream == nil || len(back.Stream.Phases) == 0 || len(back.Stream.Phases[0].Rounds) != 2 || back.Stream.Phases[0].Failure == nil {
		t.Fatalf("step round trip = %+v", back.Stream)
	}
}

func TestAskWithoutAnIssueAndFromAnIssue(t *testing.T) {
	when := time.Date(2026, 10, 11, 12, 0, 0, 0, time.UTC)
	local := FromItem(factory.Item{
		ID: 8, Title: "meter crashes", Kind: factory.KindIssue, Origin: factory.OriginTerminal, Num: 1540,
		Ask: &factory.JobAsk{Text: "Written in the terminal.", By: "santosh", At: when, Source: factory.AskTUI},
	})
	if local.Ask == nil || local.Ask.Issue != nil || local.Ask.Source != "tui" || local.Ask.Text != "Written in the terminal." || local.Ask.By != "santosh" || local.Ask.At == nil || !local.Ask.At.Equal(when) {
		t.Fatalf("local ask = %+v", local.Ask)
	}
	if back := ToItem(local); back.Ask == nil || back.Ask.Source != factory.AskTUI || back.Ask.Text != "Written in the terminal." {
		t.Fatalf("local ask round trip = %+v", back.Ask)
	}
	issue := FromItem(factory.Item{
		ID: 1, Kind: factory.KindIssue, Origin: factory.OriginForge, Num: 1538,
		URL: "https://github.com/agentfield/codeaf/issues/1538", Title: "budget caps per task", Body: "Cap each task.",
	})
	if issue.Ask == nil || issue.Ask.Issue == nil || issue.Ask.Issue.Number != 1538 || issue.Ask.Issue.URL == "" || issue.Ask.Issue.Title != "budget caps per task" || issue.Ask.Text != "Cap each task." || issue.Ask.Source != "" {
		t.Fatalf("issue ask = %+v", issue.Ask)
	}
	if back := ToItem(issue); back.Ask != nil {
		t.Fatalf("derived issue ask was stored: %+v", back.Ask)
	}
}

func TestQueueGroupsByNeedsYouKind(t *testing.T) {
	when := time.Date(2026, 10, 11, 12, 0, 0, 0, time.UTC)
	s := factory.Snapshot{Items: []factory.Item{
		{ID: 3, State: factory.StateRunning},
		{ID: 1, State: factory.StateNeedsYou, Question: "ready?", QKind: factory.QKindApprove, Changed: when},
		{ID: 9, State: factory.StateLanded, Stream: &factory.Stream{Ended: when}},
		{ID: 4, State: factory.StateNeedsYou, Question: "budget?", QKind: "cap", Cap: 5, Changed: when, Stream: &factory.Stream{Spent: 5}},
		{ID: 2, State: factory.StateNeedsYou, Question: "ready too?", QKind: factory.QKindApprove, Changed: when},
	}}
	q := FromSnapshot(s, "me")
	var got []NeedsYouGroup
	for _, g := range q.NeedsYou {
		got = append(got, g)
	}
	want := []NeedsYouGroup{
		{Kind: factory.NeedsApprovePlan, Jobs: []int{1, 2}},
		{Kind: factory.NeedsApproveProof, Jobs: []int{9}},
		{Kind: factory.NeedsSpendingLimit, Jobs: []int{4}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("groups = %+v", got)
	}
	if len(FromSnapshot(factory.Snapshot{Items: []factory.Item{{ID: 3, State: factory.StateRunning}}}, "me").NeedsYou) != 0 {
		t.Fatal("a queue with nothing waiting grouped it")
	}
}

func TestFixtureNeedsYouAndAsks(t *testing.T) {
	q := FromSnapshot(factory.Fixture(at), "me")
	var plan, proof Job
	var sawPlan, sawProof bool
	for _, j := range q.Jobs {
		switch j.ID {
		case 1:
			plan, sawPlan = j, true
		case 9:
			proof, sawProof = j, true
		case 8:
			if j.Ask == nil || j.Ask.Issue != nil || j.Ask.Source != factory.AskTUI || j.Ask.Text == "" {
				t.Fatalf("job 8 ask = %+v", j.Ask)
			}
		case 6:
			if j.Ask == nil || j.Ask.Issue == nil || j.Ask.Issue.Number != 31 {
				t.Fatalf("job 6 ask = %+v", j.Ask)
			}
		}
	}
	if !sawPlan || plan.NeedsYou == nil || plan.NeedsYou.Kind != factory.NeedsApprovePlan {
		t.Fatalf("job 1 = %+v", plan.NeedsYou)
	}
	if !sawProof || proof.NeedsYou == nil || proof.NeedsYou.Kind != factory.NeedsApproveProof || !proof.Ready {
		t.Fatalf("job 9 = %+v ready %v", proof.NeedsYou, proof.Ready)
	}
	if len(q.Jobs) != 10 {
		t.Fatalf("jobs = %d", len(q.Jobs))
	}
	if len(q.NeedsYou) != 3 || q.NeedsYou[0].Kind != factory.NeedsApprovePlan || q.NeedsYou[1].Kind != factory.NeedsApproveProof || q.NeedsYou[2].Kind != factory.NeedsFailed {
		t.Fatalf("fixture groups = %+v", q.NeedsYou)
	}
}
