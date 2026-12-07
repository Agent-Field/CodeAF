package factory

import (
	"encoding/json"
	"testing"
	"time"
)

// receiptIn is the factory's receipt of args failing in cwd on tree.
func receiptIn(args []string, cwd, tree string, accepted bool) string {
	type state struct {
		Head        string `json:"head"`
		Fingerprint string `json:"fingerprint"`
	}
	t := state{tree[:40], tree[41:]}
	raw, _ := json.Marshal(map[string]any{"check": args, "cwd": cwd, "exit": 1, "outcome": "failed", "accepted": accepted, "before": t, "after": t})
	return CheckReceiptPrefix + string(raw)
}

// acceptedOn is a Test step whose guard named words, measured by receipts,
// accepted as it stands by the owner.
func acceptedOn(words string, receipts ...string) Phase {
	ph := Phase{Name: "test", State: PhaseWaiting, Round: 2, Result: &StageResult{Notes: append([]string{unresolvedCheckPrefix + " " + words}, receipts...)}}
	AcceptStep(&ph, "", AcceptedByOwner, time.Time{})
	ph.State = PhaseDone
	return ph
}

// THE OWNER'S ACCEPTANCE BINDS THE ONE RECEIPT IT NAMES (integrator review of
// live8). The guard's line names a check by its program's file name and the
// folder it ran in; the acceptance used to bind the last receipt whose
// arguments matched, whatever its folder. Two receipts of the same command in
// two folders are two checks: the acceptance binds the one in the folder its
// line names, with that receipt's full arguments, folder and identity, and a
// later step carries only that check in that folder.
func TestAnAcceptanceBindsTheReceiptInTheFolderItNames(t *testing.T) {
	args := []string{"python3", "-m", "pytest"}
	words := "'python3' '-m' 'pytest' (in /w/a) · failed"
	test := acceptedOn(words, receiptIn(args, "/w/a", treeA, false), receiptIn(args, "/w/b", treeB, false))
	got := test.Accepted.Checks[0]
	if got.ID != CheckCommand(args) || got.Cwd != "/w/a" || got.Revision != treeA || got.Receipt == "" {
		t.Fatalf("the acceptance bound %+v; want the receipt in /w/a on treeA", got)
	}
	it := Item{Stream: &Stream{Phases: []Phase{test, {Name: "proof", State: PhaseRunning, Round: 1}}}}
	claim := Claim{Text: "pytest still fails.", Check: CheckCommand(args)}
	if c := CarryAccepted(it, 1, StageResult{Claims: []Claim{claim}, Notes: []string{receiptIn(args, "/w/b", treeA, true)}})[0]; c.Medium == MediumAccepted {
		t.Fatal("the same command failing in another folder was carried as the accepted one")
	}
	c := CarryAccepted(it, 1, StageResult{Claims: []Claim{claim}, Notes: []string{receiptIn(args, "/w/a", treeA, true)}})[0]
	if c.Medium != MediumAccepted {
		t.Fatal("the accepted check in its own folder was not carried")
	}
	it.Stream.Phases[1].Result = &StageResult{Claims: []Claim{c}, Notes: []string{receiptIn(args, "/w/b", treeA, true)}}
	if CarriedHolds(it, c) {
		t.Fatal("a carry holds on a receipt from another folder")
	}
}

// Two receipts that differ only in the program's path both match a line
// that names the program by its file name. The acceptance cannot tell which
// the owner saw, so it binds neither and carries nothing.
func TestAnAcceptanceThatCouldBindTwoReceiptsBindsNone(t *testing.T) {
	words := "'python3' '-m' 'pytest' (in /w) · failed"
	test := acceptedOn(words,
		receiptIn([]string{"/usr/bin/python3", "-m", "pytest"}, "/w", treeA, false),
		receiptIn([]string{"/opt/py/bin/python3", "-m", "pytest"}, "/w", treeA, false))
	got := test.Accepted.Checks[0]
	if got.ID != "" || got.Receipt != "" || got.Revision != "" || !got.Ambiguous {
		t.Fatalf("an ambiguous acceptance bound %+v; want it refused as ambiguous", got)
	}
	it := Item{Stream: &Stream{Phases: []Phase{test, {Name: "proof", State: PhaseRunning, Round: 1}}}}
	claim := Claim{Text: "pytest still fails.", Check: CheckCommand([]string{"/usr/bin/python3", "-m", "pytest"})}
	if c := CarryAccepted(it, 1, StageResult{Claims: []Claim{claim}, Notes: []string{receiptIn([]string{"/usr/bin/python3", "-m", "pytest"}, "/w", treeA, true)}})[0]; c.Medium == MediumAccepted {
		t.Fatal("an ambiguous acceptance carried a claim")
	}
}
