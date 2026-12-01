package serve_test

import (
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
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
