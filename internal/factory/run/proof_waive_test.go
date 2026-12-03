package run

import (
	"context"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// t-dqld: Accept as is on a proof that showed 6 of 7 claims waives the one it
// did not show. The job goes on as an accepted proof would: no Prove repair
// round, a record of who waived which claims, and nothing left for Auto to
// pause or repair on. The brief's perf claim ("keeps 60 fps") was reported
// unshown by Write as well; Proof's later verdict is the one the person waived.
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
		it.Autonomy, it.Cap, it.Assignee = factory.AutonomyAuto, 10, "sam"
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
	it := g.waitState(id, factory.StateLanded)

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
