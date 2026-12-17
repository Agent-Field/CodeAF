package factory

import (
	"strings"
	"testing"
	"time"
)

const stuckCheck = "'go' 'test' './internal/home' '-count=1' (in /work/codeaf-1758) · failed"

// stuckTest is a job waiting on its Test step with one red check, the way
// codeaf#1758 stood on 2026-11-09.
func stuckTest() Item {
	return Item{
		ID: 31, Kind: KindIssue, State: StateNeedsYou, QKind: QKindOutOfAttempts,
		Question: "test is not green after 2 rounds: verification blocked: " + stuckCheck + " · try again, send it back, or stop the job?",
		Stages: []Stage{
			{Name: "write", Until: UntilDone, On: true},
			{Name: "test", Until: UntilGreen, Max: 2, On: true},
			{Name: "proof", Until: UntilProven, On: true},
		},
		Stream: &Stream{Cur: 1, Phases: []Phase{
			{Name: "write", State: PhaseDone, Result: &StageResult{Done: true}},
			{Name: "test", State: PhaseWaiting, Round: 2, Result: &StageResult{Exit: 1, Notes: []string{
				"Command receipt: {}", unresolvedCheckPrefix + " " + stuckCheck,
			}}},
			{Name: "proof", State: PhasePending},
		}},
	}
}

func TestAcceptIsOfferedOnlyOnAJudgingStepThatReported(t *testing.T) {
	if it := stuckTest(); !OffersAccept(it) || !strings.Contains(strings.Join(OutOfAttemptChoices(it), " "), ChoiceAccept) {
		t.Fatal("a Test step stuck on a red check does not offer accept")
	}
	for name, change := range map[string]func(*Item){
		"not waiting on the person": func(it *Item) { it.State = StateRunning },
		"another question":          func(it *Item) { it.QKind = QKindApprove },
		"a step that makes work":    func(it *Item) { it.Stream.Cur = 0; it.Stream.Phases[0].State = PhaseWaiting },
		"a step that never reported": func(it *Item) {
			it.Stream.Phases[1].Result = &StageResult{Output: "stopped without reporting"}
		},
		"no result at all":         func(it *Item) { it.Stream.Phases[1].Result = nil },
		"a check the machine cut":  func(it *Item) { it.Stream.Phases[1].Verification = &StepVerification{State: "incomplete"} },
		"a command step":           func(it *Item) { it.Stages[1].Kind = StageCheck },
		"after a pull request":     func(it *Item) { it.PullRequest = &PullRequest{Number: 4} },
		"while following the PR":   func(it *Item) { it.FollowUp = &PRFollowUp{} },
		"a job its person stopped": func(it *Item) { stopped := true; it.PersonStopped = &stopped },
	} {
		it := stuckTest()
		change(&it)
		if StoppedByPerson(it) != (name == "a job its person stopped") {
			t.Fatalf("%s: fixture does not set what it names", name)
		}
		if OffersAccept(it) {
			t.Errorf("%s: accept is offered", name)
		}
		if strings.Contains(strings.Join(OutOfAttemptChoices(it), " "), ChoiceAccept) {
			t.Errorf("%s: accept is among the choices", name)
		}
	}
	// Review with open findings and Proof with a claim not shown are judging steps too.
	review := stuckTest()
	review.Stages[1] = Stage{Name: "test", Until: UntilClean, On: true}
	review.Stream.Phases[1].Result = &StageResult{Done: true, Findings: 2}
	if !OffersAccept(review) {
		t.Error("a step with open findings does not offer accept")
	}
}

func TestOnlyTheWordAcceptIsAccept(t *testing.T) {
	for words, want := range map[string]string{
		"accept": ChoiceAccept, " Accept ": ChoiceAccept, "accept it": ChoiceCancel, "": ChoiceCancel,
		ChoiceTryOnceMore: ChoiceTryOnceMore, ChoiceSendBack + ": redo": ChoiceSendBack,
	} {
		if got := OutOfAttemptsChoice(false, words); got != want {
			t.Errorf("%q reads as %s, want %s", words, got, want)
		}
	}
	if OutOfAttemptsChoice(true, "") != ChoiceTryOnceMore {
		t.Error("a bare yes is no longer try once more")
	}
}

func TestAcceptingAStepKeepsWhatWasAcceptedInItsNotes(t *testing.T) {
	it := stuckTest()
	ph := &it.Stream.Phases[1]
	what := AcceptStep(ph, StuckReason(it.Question), AcceptedByOwner, time.Time{})
	if len(what) != 1 || what[0] != stuckCheck {
		t.Fatalf("accepted %q", what)
	}
	if got := strings.Join(ph.Result.Notes, "\n"); strings.Contains(got, unresolvedCheckPrefix) || !strings.Contains(got, AcceptedPrefix+" "+stuckCheck) || !strings.Contains(got, "Command receipt: {}") {
		t.Fatalf("notes:\n%s", got)
	}
	if ph.Result.Exit != 1 || ph.Result.Done {
		t.Fatal("accepting rewrote what the step reported")
	}
	// Nothing is accepted until the step is done.
	if len(AcceptedSteps(it)) != 0 {
		t.Fatal("a waiting step reads as accepted")
	}
	ph.State = PhaseDone
	steps := AcceptedSteps(it)
	if len(steps) != 1 || steps[0].Step != "test" || strings.Join(AcceptedFailures(it), "|") != stuckCheck {
		t.Fatalf("accepted steps %+v", steps)
	}
	// A shortfall with no failing check keeps the reason it was asked with.
	review := Phase{Name: "review", Result: &StageResult{Done: true, Findings: 2}}
	if what := AcceptStep(&review, StuckReason("review is not clean: 2 findings · try again, or stop the job?"), AcceptedByOwner, time.Time{}); len(what) != 1 || what[0] != "review is not clean: 2 findings" {
		t.Fatalf("accepted %q", what)
	}
}

func TestThePullRequestNamesWhatTheOwnerAccepted(t *testing.T) {
	it := stuckTest()
	if strings.Contains(PublishBody(it, ""), "accepted") {
		t.Fatal("a job with nothing accepted says accepted")
	}
	AcceptStep(&it.Stream.Phases[1], "", AcceptedByOwner, time.Time{})
	it.Stream.Phases[1].State = PhaseDone
	body := PublishBody(it, "")
	if !strings.Contains(body, "- test: accepted by the owner as it stands, with these unresolved:\n  - `go test ./internal/home -count=1 · failed`\n") {
		t.Fatalf("body:\n%s", body)
	}
	if strings.Contains(body, "/work/codeaf-1758") {
		t.Fatalf("the body names the machine's checkout:\n%s", body)
	}
}

// The accepted note names nobody, since the job's main agent may accept too,
// and a note saved before that is read as the same note.
func TestAnAcceptedNoteNamesNobodyAndTheOldSpellingStillReads(t *testing.T) {
	if strings.Contains(AcceptedPrefix, "owner") {
		t.Fatalf("the accepted note credits the owner: %q", AcceptedPrefix)
	}
	for _, n := range []string{AcceptedPrefix + " go test ./... · failed", "Accepted by the owner: go test ./... · failed"} {
		rest, ok := CutAccepted(n)
		if !ok || strings.TrimSpace(rest) != "go test ./... · failed" {
			t.Errorf("CutAccepted(%q) = %q, %v", n, rest, ok)
		}
	}
	if _, ok := CutAccepted("Unresolved verification command failed: go test"); ok {
		t.Error("an unresolved check reads as accepted")
	}
}

// A step's limitations are not claims: they never stop the job, and the PR
// lists each once for its reviewer.
func TestLimitationsReachThePRAndNeverStopTheStep(t *testing.T) {
	proof, _ := ShippedStage("proof")
	write, _ := ShippedStage("write")
	res := StageResult{Done: true, Limitations: []string{"No iPhone here to measure frame rate", "the sandbox refuses the pager's kill"}}
	if !Met(write, res) {
		t.Fatal("a write with limitations is not met")
	}
	it := Item{ID: 1, Num: 4, Kind: KindIssue, Title: "Bounce slider", Stages: []Stage{write, proof},
		Stream: &Stream{Phases: []Phase{
			{Name: "write", State: PhaseDone, Result: &res},
			{Name: "proof", State: PhaseDone, Result: &StageResult{Done: true, Limitations: []string{"no iphone here to measure frame rate."}}},
		}}}
	body := PublishBody(it, "")
	for _, want := range []string{"- Not checked here: No iPhone here to measure frame rate.", "- Not checked here: The sandbox refuses the pager's kill."} {
		if !strings.Contains(body, want) {
			t.Fatalf("the PR lacks %q:\n%s", want, body)
		}
	}
	if n := strings.Count(strings.ToLower(body), "measure frame rate"); n != 1 {
		t.Fatalf("a limitation two steps said is listed %d times:\n%s", n, body)
	}
}

// Where another round cannot get further, Accept is the answer that works:
// a Write with no change, the same checks failing on an unchanged checkout,
// or claims this environment can never show. A step that can still get
// further, or that cannot be accepted, gets no such pick.
func TestRetryCannotHelpOnlyWhereAnotherRoundCannotGetFurther(t *testing.T) {
	write, _ := ShippedStage("write")
	test, _ := ShippedStage("test")
	proof, _ := ShippedStage("proof")
	stuck := func(st Stage, ph Phase) Item {
		ph.Name, ph.State = st.Name, PhaseWaiting
		return Item{ID: 1, Num: 1, Kind: KindIssue, ChangeBase: "base", Stages: []Stage{st}, Stream: &Stream{Phases: []Phase{ph}}}
	}
	cases := map[string]struct {
		it   Item
		want bool
	}{
		"a write with no change":   {stuck(write, Phase{Result: &StageResult{UnchangedWriteBase: "base", Output: WriteUnchanged + "\nIf none is needed…"}}), true},
		"a stale comparison":       {stuck(write, Phase{Result: &StageResult{UnchangedWriteBase: "old", Output: WriteUnchanged}}), false},
		"an unverified write":      {stuck(write, Phase{Result: &StageResult{Output: WriteUnchanged}}), false},
		"a write half done":        {stuck(write, Phase{Result: &StageResult{Output: "half way"}}), false},
		"the same checks failed":   {stuck(test, Phase{Note: "test" + SameChecksWaiting, Result: &StageResult{Output: "1 failed", Notes: []string{unresolvedCheckPrefix + " make test · failed"}}}), true},
		"checks that may pass":     {stuck(test, Phase{Note: "test is out of rounds", Result: &StageResult{Output: "1 failed", Notes: []string{unresolvedCheckPrefix + " make test · failed"}}}), false},
		"claims never showable":    {stuck(proof, Phase{Result: &StageResult{Claims: []Claim{{Text: "a", OK: true}, {Text: "60 fps", CannotShow: "no iPhone here"}}}}), true},
		"a claim a retry may show": {stuck(proof, Phase{Result: &StageResult{Claims: []Claim{{Text: "60 fps", CannotShow: "no iPhone here"}, {Text: "renders"}}}}), false},
	}
	for name, tc := range cases {
		if got := RetryCannotHelp(tc.it, 0); got != tc.want {
			t.Errorf("%s: RetryCannotHelp = %v, want %v", name, got, tc.want)
		}
	}
	published := stuck(write, Phase{Result: &StageResult{UnchangedWriteBase: "base", Output: WriteUnchanged}})
	published.PullRequest = &PullRequest{Number: 3}
	if RetryCannotHelp(published, 0) {
		t.Error("a step that cannot be accepted was picked for accepting")
	}
}
