package serve_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

// legacyAcceptedJob is a landed job whose Proof was accepted before codeaf
// recorded who accepted: the acceptance lives only in the step's note.
func legacyAcceptedJob() factory.Item {
	missing := factory.Claim{Text: "no secret is committed", Evidence: "a key-shaped string in testdata", Medium: "test"}
	proof := factory.Phase{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone, Round: 3, Result: &factory.StageResult{
		Done: true, Claims: []factory.Claim{missing}, Notes: []string{factory.AcceptedPrefix + " the string is a test fixture"}}}
	return factory.Item{Kind: factory.KindIssue, State: factory.StateLanded, Cap: 10, Assignee: "sam", Publish: "pr", HeadCommit: "abc",
		Proof:  []factory.Claim{missing},
		Stages: []factory.Stage{{Name: "write", Kind: factory.StageChat, On: true}, {Name: "proof", Kind: factory.StageChat, On: true, Until: factory.UntilProven}},
		Stream: &factory.Stream{Cur: 1, Phases: []factory.Phase{
			{Name: "write", Kind: factory.StageChat, State: factory.PhaseDone, Round: 1, Result: &factory.StageResult{Done: true}},
			proof,
		}}}
}

// A JOB LANDED WITH A LEGACY ACCEPT SAYS SO AND TAKES THE OWNER'S
// RE-APPROVAL. Its reader shows the step needing re-approval and offers the
// door; only the job's owner may press it, only for that step, once. Then
// the claim no longer stands and the publish approval is offered again.
func TestTheOwnerReapprovesALegacyAccept(t *testing.T) {
	f := newV2Jobs(t)
	it := f.create(t, legacyAcceptedJob())
	j := f.read(t, it)
	if !slices.Contains(j.Offers, factory.Offer{Action: factory.DoReapprove, By: factory.OfferByYou}) {
		t.Fatalf("offers %+v; want reapprove", j.Offers)
	}
	needs := false
	for _, s := range j.Steps {
		needs = needs || (s.Name == "proof" && s.NeedsReapproval)
	}
	if !needs {
		t.Fatal("the proof step does not say it needs re-approval")
	}
	f.person = "mei"
	f.post(t, it, "reapprove", `{"step":"proof"}`, 403)
	f.person = "sam"
	f.post(t, it, "reapprove", `{"step":"write"}`, 409)
	f.post(t, it, "reapprove", `{"step":"proof"}`, 200)
	f.post(t, it, "reapprove", `{"step":"proof"}`, 409)
	got, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec := got.Stream.Phases[1].Accepted; rec == nil || rec.By != factory.AcceptedByOwner || len(factory.FailingFindings(got)) != 0 {
		t.Fatalf("after the owner's re-approval: record %+v, findings %+v", rec, factory.FailingFindings(got))
	}
	if j := f.read(t, it); slices.Contains(j.Offers, factory.Offer{Action: factory.DoReapprove, By: factory.OfferByYou}) {
		t.Fatal("re-approve is still offered")
	}
}

func TestApprovalHonorsExplicitManagerAcceptanceOfUnshownProof(t *testing.T) {
	f := newV2Jobs(t)
	job := legacyAcceptedJob()
	it := f.create(t, job)
	f.person = "sam"
	f.post(t, it, "approve", `{"commit":"abc"}`, 409)
	if err := f.st.Update(it.ID, func(j *factory.Item) error {
		proof := &j.Stream.Phases[1]
		proof.At = now
		factory.AcceptStep(proof, "could not verify on the finished checkout", factory.AcceptedByManager, now)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := run.ApprovalRefused(&got, false); err != nil {
		t.Fatalf("manager-accepted proof blocked approval: %v", err)
	}
	if body := factory.PublishBody(got, ""); !strings.Contains(body, "Unproven claim accepted by the manager: no secret is committed") {
		t.Fatalf("pull request body did not list the unproven claim and its decision: %s", body)
	}
}

// A RE-APPROVAL IS ATTRIBUTABLE TO THE JOB'S RECORDED OWNER (integrator
// review of live8). The owner door let anyone through on a job with no
// person yet, and every caller a Personal factory admits; and a job that had
// not landed could be re-approved. Each is refused now, inside the write.
func TestOnlyTheRecordedOwnerReapprovesALandedJob(t *testing.T) {
	t.Run("a team job with no person", func(t *testing.T) {
		f := newV2Jobs(t)
		job := legacyAcceptedJob()
		job.Assignee = ""
		it := f.create(t, job)
		f.person = "mei"
		f.post(t, it, "reapprove", `{"step":"proof"}`, 403)
		assertNotReapproved(t, f, it)
	})
	t.Run("a Personal factory's other caller", func(t *testing.T) {
		f := newV2Jobs(t)
		f.h.Close()
		f.cfg.Mode = api.FactorySolo
		f.h = serve.New(f.seam, f.cfg)
		it := f.create(t, legacyAcceptedJob())
		f.person = "mei"
		f.post(t, it, "reapprove", `{"step":"proof"}`, 403)
		assertNotReapproved(t, f, it)
		f.person = "sam"
		f.post(t, it, "reapprove", `{"step":"proof"}`, 200)
	})
	t.Run("a job that has not landed", func(t *testing.T) {
		f := newV2Jobs(t)
		job := legacyAcceptedJob()
		job.State = factory.StateRunning
		it := f.create(t, job)
		f.post(t, it, "reapprove", `{"step":"proof"}`, 409)
		assertNotReapproved(t, f, it)
	})
}

func assertNotReapproved(t *testing.T, f *v2Jobs, it factory.Item) {
	t.Helper()
	got, err := f.st.Get(it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec := got.Stream.Phases[1].Accepted; rec != nil {
		t.Fatalf("the step was re-approved: %+v", rec)
	}
}

// can.reapprove is the door for this caller right now: the job's recorded
// owner, on a landed job with a step waiting for them; nobody on a job with
// no person.
func TestCanReapproveIsTheRecordedOwnersOnly(t *testing.T) {
	f := newV2Jobs(t)
	it := f.create(t, legacyAcceptedJob())
	if !f.read(t, it).Can.Reapprove {
		t.Fatal("the owner is not offered re-approve")
	}
	f.person = "mei"
	if f.read(t, it).Can.Reapprove {
		t.Fatal("another person is offered re-approve")
	}
	job := legacyAcceptedJob()
	job.Assignee = ""
	nobody := f.create(t, job)
	if f.read(t, nobody).Can.Reapprove {
		t.Fatal("re-approve is offered on a job with no person")
	}
}
