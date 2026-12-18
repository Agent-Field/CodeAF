package run

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// t-dqld: Accept as is on a proof that showed 6 of 7 claims waives the one it
// did not show. The job goes on as an accepted proof would: no Prove repair
// round, a record of who waived which claims, and nothing left for Auto to
// pause or repair on once the person switches the job to Auto. The brief's
// perf claim ("keeps 60 fps") was reported unshown by Write as well; Proof's
// later verdict is the one the person waived. Since 2026-12-16 a job already
// in Auto does not ask (TestAutoAcceptsAProofThatCouldNotShowAClaimAndSaysSo).
func TestAcceptAsIsWaivesAnUnprovenProofAndTheJobMovesOn(t *testing.T) {
	const fps = "keeps 60 fps"
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(_ context.Context, job Job) (factory.StageResult, error) {
			if job.Stage.Name != "proof" {
				return factory.StageResult{Done: true, Claims: []factory.Claim{{Text: fps, Medium: "benchmark"}}}, nil
			}
			r := sixOfSeven()
			r.Claims[6] = factory.Claim{Text: fps, Medium: "benchmark", CannotShow: "no measurement here"}
			return r, nil
		}),
	}, nil)
	id := g.add("M7.6 Audio and HUD", chat("write"), proofStep(1))
	if err := g.st.Update(id, func(it *factory.Item) error {
		it.Autonomy, it.Cap, it.Assignee = factory.AutonomyManual, 10, "sam"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	asked := g.waitState(id, factory.StateNeedsYou)
	if !factory.OffersAccept(asked) {
		t.Fatalf("the proof ask does not offer accept: %q", asked.Question)
	}
	if err := g.r.Answer(id, true, factory.ChoiceAccept); err != nil {
		t.Fatal(err)
	}
	g.waitState(id, factory.StateLanded)
	if err := g.st.Update(id, func(it *factory.Item) error {
		it.Autonomy = factory.AutonomyAuto
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	it, err := g.st.Get(id)
	if err != nil {
		t.Fatal(err)
	}

	if r, due := factory.AutoRepairDue(it); due {
		t.Fatalf("Auto would start a Prove repair round: %s", r.Words())
	}
	if why := factory.AutonomyBlockReason(it); why != "" {
		t.Fatalf("the waived job is still paused: %s", why)
	}
	for _, ph := range it.Stream.Phases {
		if strings.HasPrefix(ph.Name, "prove") {
			t.Fatalf("a repair round was added: %+v", ph)
		}
	}
	proof := it.Stream.Phases[1]
	if proof.State != factory.PhaseDone || proof.Accepted == nil {
		t.Fatalf("proof = %+v", proof)
	}
	if proof.Accepted.Handle != "sam" || strings.Join(proof.Accepted.Waived, "|") != fps {
		t.Fatalf("the waiver names %q waiving %q, want sam waiving %q", proof.Accepted.Handle, proof.Accepted.Waived, fps)
	}
	var step *api.Step
	for i, s := range api.FromItem(it).Steps {
		if s.Name == "proof" {
			step = &api.FromItem(it).Steps[i]
		}
	}
	if step == nil || step.Passed == nil || !step.Passed.Accepted || step.Passed.Handle != "sam" || strings.Join(step.Passed.Waived, "|") != fps {
		t.Fatalf("the job's proof step on the wire = %+v", step)
	}
}

// THE OWNER'S CALL OF 2026-12-16: in Auto, a check the job cannot meet advises
// rather than stops. A Proof that could not show one claim (job 13 stopped for
// a person three times over a check it could not make pass) is taken as it
// stands, recorded as Auto's and not the person's, and said so in the PR.
func TestAutoAcceptsAProofThatCouldNotShowAClaimAndSaysSo(t *testing.T) {
	const fps = "keeps 60 fps"
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(_ context.Context, job Job) (factory.StageResult, error) {
			if job.Stage.Name != "proof" {
				return factory.StageResult{Done: true}, nil
			}
			r := sixOfSeven()
			r.Claims[6] = factory.Claim{Text: fps, Medium: "benchmark", CannotShow: "no measurement here"}
			return r, nil
		}),
	}, nil)
	id := g.add("M7.6 Audio and HUD", chat("write"), proofStep(1))
	if err := g.st.Update(id, func(it *factory.Item) error {
		it.Autonomy, it.Cap, it.Assignee = factory.AutonomyAuto, 10, "sam"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	it := g.waitState(id, factory.StateLanded)
	if it.Question != "" {
		t.Fatalf("Auto asked the person: %q", it.Question)
	}
	proof := it.Stream.Phases[1]
	if proof.State != factory.PhaseDone || proof.Accepted == nil || proof.Accepted.By != factory.AcceptedByAuto {
		t.Fatalf("proof = %+v, want it accepted by Auto", proof)
	}
	if proof.Accepted.Handle != "" {
		t.Fatalf("Auto's acceptance names %q as if a person took it", proof.Accepted.Handle)
	}
	if r, due := factory.AutoRepairDue(it); due {
		t.Fatalf("Auto would repair what it took as it stands: %s", r.Words())
	}
	if why := factory.AutonomyBlockReason(it); why != "" {
		t.Fatalf("the job is paused: %s", why)
	}
	if len(factory.NeedsReapproval(it)) > 0 {
		t.Fatal("Auto's acceptance waits for a person to approve it again")
	}
	if body := factory.PublishBody(it, ""); !strings.Contains(body, "Unproven claim accepted in Auto mode: "+fps) {
		t.Fatalf("the PR does not say Auto took the unshown claim:\n%s", body)
	}
}

// Auto advises only on a check: a plan or a write that runs out of rounds
// still stops for the person.
func TestAutoStillStopsForAStepThatIsNotACheck(t *testing.T) {
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(_ context.Context, job Job) (factory.StageResult, error) {
			return factory.StageResult{Done: false, Output: "the plan needs the person's choice of store"}, nil
		}),
	}, nil)
	plan := chat("plan")
	plan.Max = 1
	id := g.add("Pick a store", plan)
	if err := g.st.Update(id, func(it *factory.Item) error {
		it.Autonomy, it.Cap, it.Assignee = factory.AutonomyAuto, 10, "sam"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	it := g.waitState(id, factory.StateNeedsYou)
	if ph := it.Stream.Phases[0]; ph.Accepted != nil {
		t.Fatalf("Auto took a plan as it stands: %+v", ph.Accepted)
	}
}

// t-dqld live check (job 16): an Accept as is answered where the factory holds
// the job ([AnswerHeld]) recorded the waiver with no one's name, so the job's
// Proof row could not say who waived it. The answer names the job's person as
// the other accept path does.
func TestAnAcceptAnsweredWhereTheJobIsHeldNamesWhoWaivedIt(t *testing.T) {
	g := newRig(t, map[factory.StageKind]Executor{
		factory.StageChat: ExecutorFunc(func(_ context.Context, job Job) (factory.StageResult, error) {
			r := sixOfSeven()
			r.Claims[6] = factory.Claim{Text: "keeps 60 fps on an iPhone 12", Medium: "benchmark", CannotShow: "no iPhone here"}
			return r, nil
		}),
	}, nil)
	id := g.add("Bounce speed slider", proofStep(1))
	if err := g.st.Update(id, func(it *factory.Item) error {
		it.Autonomy, it.Cap, it.Assignee = factory.AutonomyManual, 10, "sam"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := g.r.Launch(id); err != nil {
		t.Fatal(err)
	}
	it := g.waitState(id, factory.StateNeedsYou)
	if err := AnswerHeld(&it, true, time.Now(), factory.ChoiceAccept); err != nil {
		t.Fatal(err)
	}
	proof := it.Stream.Phases[0]
	if proof.Accepted == nil || proof.Accepted.Handle != "sam" {
		t.Fatalf("the held answer's acceptance = %+v, want it to name sam", proof.Accepted)
	}
}
