package factory

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// legacyAccepted is acceptedProof as jobs landed before codeaf recorded who
// accepted: the proof step's acceptance either lives only in its note, or is
// a record that names nobody.
func legacyAccepted(noteOnly bool) Item {
	it := acceptedProof()
	ph := &it.Stream.Phases[1]
	if noteOnly {
		ph.Accepted = nil
	} else {
		ph.Accepted.By = ""
	}
	return it
}

// LEGACY ACCEPTS STILL FAIL CLOSED, AND SAY SO. A note, or a record that
// names nobody, accepts nothing: the claim still stands and the publish
// approval still refuses it. The job does not stop there in silence. It
// names the step that needs the owner's approval again and offers the door
// that gives it.
func TestALegacyAcceptStillCountsForNothingButAsksForReapproval(t *testing.T) {
	for name, noteOnly := range map[string]bool{"a note only": true, "a record naming nobody": false} {
		it := legacyAccepted(noteOnly)
		missing := it.Proof[1]
		if FindingAccepted(it, OverrideProof, missing) || len(FailingFindings(it)) != 1 {
			t.Fatalf("%s: a legacy accept counted for the claim", name)
		}
		if got := NeedsReapproval(it); !slices.Equal(got, []string{"proof"}) {
			t.Fatalf("%s: needs re-approval = %v, want the proof step", name, got)
		}
		w := WaitOf(it)
		if !strings.Contains(w.Words, "accepted before codeaf recorded who accepted it") || !strings.Contains(w.Words, "proof") {
			t.Fatalf("%s: the wait reads %q; want it to say the step needs approving again", name, w.Words)
		}
		if !slices.Contains(OffersOf(it), Offer{Action: DoReapprove, By: OfferByYou}) {
			t.Fatalf("%s: offers %+v; want re-approve for the person", name, OffersOf(it))
		}
		if slices.Contains(OffersOf(it), Offer{Action: DoReapprove, By: OfferByMainAgent}) {
			t.Fatalf("%s: the main agent is offered the owner's re-approval", name)
		}
		if _, due := AutoRepairDue(it); due {
			t.Fatalf("%s: Auto repairs a finding its owner accepted and is asked to approve again", name)
		}
	}
}

// The owner's record needs nothing more. The main agent's let the run go on
// and counts for nothing later, so a job that lands on it waits for the
// owner too, in words that say the main agent accepted, and the owner's
// approval of it makes it theirs.
func TestOnlyAnAcceptanceThatIsNotTheOwnersWaitsForThem(t *testing.T) {
	if got := NeedsReapproval(acceptedProof()); len(got) != 0 {
		t.Fatalf("an owner's record needs re-approval: %v", got)
	}
	it := acceptedProof()
	it.Stages[1].Until = UntilGreen
	it.Stream.Phases[1].Accepted.By = AcceptedByManager
	if got := NeedsReapproval(it); !slices.Equal(got, []string{"proof"}) || len(FailingFindings(it)) != 1 {
		t.Fatalf("a manager's acceptance: needs %v, findings %v; want the owner asked and the claim standing", got, FailingFindings(it))
	}
	if w := WaitOf(it); !strings.Contains(w.Words, "The main agent accepted proof") {
		t.Fatalf("the wait reads %q", w.Words)
	}
	if err := ReapproveStep(&it, "proof", "sam"); err != nil || it.Stream.Phases[1].Accepted.By != AcceptedByOwner || len(FailingFindings(it)) != 0 {
		t.Fatalf("the owner's approval of the manager's acceptance: %v %+v", err, it.Stream.Phases[1].Accepted)
	}
}

// THE OWNER'S RE-APPROVAL IS A NEW OWNER'S RECORD on the step as it stands:
// it names the owner, binds the result that was accepted, keeps the reason,
// and the claim stops standing. It writes nothing for a step that does not
// need it, and a step run again since needs a fresh acceptance instead.
func TestTheOwnersReapprovalWritesTheOwnersRecord(t *testing.T) {
	for name, noteOnly := range map[string]bool{"a note only": true, "a record naming nobody": false} {
		it := legacyAccepted(noteOnly)
		at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
		it.Stream.Phases[1].At = at
		if it.Stream.Phases[1].Accepted != nil {
			it.Stream.Phases[1].Accepted.At = at
		}
		if err := ReapproveStep(&it, "proof", "sam"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		rec := it.Stream.Phases[1].Accepted
		if rec == nil || rec.By != AcceptedByOwner || !rec.At.Equal(at) || rec.Round != 3 || !strings.Contains(rec.Why, "test fixture") {
			t.Fatalf("%s: record %+v", name, rec)
		}
		if !FindingAccepted(it, OverrideProof, it.Proof[1]) || len(FailingFindings(it)) != 0 || len(NeedsReapproval(it)) != 0 {
			t.Fatalf("%s: the claim still stands after the owner's re-approval", name)
		}
	}
	it := acceptedProof()
	if err := ReapproveStep(&it, "proof", "sam"); err == nil {
		t.Fatal("re-approved a step that holds the owner's record")
	}
	it = legacyAccepted(true)
	it.Stream.Phases[1].Result = &StageResult{Done: true, Claims: []Claim{it.Proof[1]}}
	if err := ReapproveStep(&it, "proof", "sam"); err == nil {
		t.Fatal("re-approved a step whose notes no longer say it was accepted")
	}
}

// A RE-APPROVAL IS THE RECORDED OWNER'S, ON A LANDED JOB (integrator review
// of live8). The door's owner check let any authorised caller of a Personal
// factory, and anyone at all on a job with no person yet, write a record that
// says "owner"; and the step could be re-approved on a job that had not
// landed. The write itself now names the caller, who must be the job's
// recorded person, and the job must have landed. The record keeps who.
func TestAReapprovalIsTheRecordedOwnersOnALandedJob(t *testing.T) {
	refused := map[string]func(*Item) string{
		"someone else":              func(*Item) string { return "mei" },
		"no recorded owner":         func(it *Item) string { it.Assignee = ""; return "sam" },
		"no caller":                 func(*Item) string { return "" },
		"a job that has not landed": func(it *Item) string { it.State = StateRunning; return "sam" },
	}
	for name, set := range refused {
		it := legacyAccepted(true)
		who := set(&it)
		if err := ReapproveStep(&it, "proof", who); err == nil || it.Stream.Phases[1].Accepted != nil {
			t.Errorf("%s: re-approved (%v)", name, err)
		}
	}
	it := legacyAccepted(true)
	if err := ReapproveStep(&it, "proof", "Sam"); err != nil {
		t.Fatal(err)
	}
	if rec := it.Stream.Phases[1].Accepted; rec == nil || rec.By != AcceptedByOwner || rec.Handle != "sam" {
		t.Fatalf("the owner's re-approval recorded %+v", rec)
	}
}
