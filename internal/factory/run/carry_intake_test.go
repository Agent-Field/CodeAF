package run

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const (
	intakeTree = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa 1111111111111111111111111111111111111111"
)

var intakeArgs = []string{"go", "test", "./..."}

// intakeReceipt is the factory's receipt of go test failing on intakeTree.
func intakeReceipt(accepted bool) string {
	type tree struct {
		Head        string `json:"head"`
		Fingerprint string `json:"fingerprint"`
	}
	raw, _ := json.Marshal(struct {
		Check    []string `json:"check"`
		Cwd      string   `json:"cwd"`
		Outcome  string   `json:"outcome"`
		Accepted bool     `json:"accepted"`
		Before   tree     `json:"before"`
		After    tree     `json:"after"`
	}{intakeArgs, "/w", "failed", accepted, tree{intakeTree[:40], intakeTree[41:]}, tree{intakeTree[:40], intakeTree[41:]}})
	return factory.CheckReceiptPrefix + string(raw)
}

// ownerAcceptedTest is a job a worker runs whose Test step the owner accepted
// with go test failing on intakeTree, now at Proof.
func ownerAcceptedTest(now time.Time) factory.Item {
	it := heldAtTest()
	test := &it.Stream.Phases[0]
	test.Result.Notes = append(test.Result.Notes, intakeReceipt(false))
	factory.AcceptStep(test, "go test fails on base too", factory.AcceptedByOwner, now)
	test.State, test.At = factory.PhaseDone, now
	it.State, it.Question, it.QKind = factory.StateRunning, "", ""
	it.Stream.Cur = 1
	return it
}

// A WORKER'S REPORT CANNOT VOUCH FOR ITS OWN CARRY (integrator review of
// live8). The owner's acceptance of go test on Test is real; the worker's
// Proof report marks its claim carried from it with no receipt of Proof
// measuring go test. The server put the claim on Proof before checking that a
// later step reported it, so the report was its own witness. Now the server
// works the carry out itself from the report's receipts.
func TestAWorkersCarryNeedsItsOwnStepsReceipt(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	it := ownerAcceptedTest(now)
	check := factory.CheckCommand(intakeArgs)
	forged := factory.Claim{Text: "go test still fails.", Medium: factory.MediumAccepted, Check: check,
		Carried: factory.CarriedAcceptance{Step: "test", Round: 2, Check: check, Revision: intakeTree}}
	if err := ApplyReport(&it, factory.RunReport{Claims: []factory.Claim{forged}, Stages: []factory.StageReport{{Name: "proof", State: factory.PhaseDone, Round: 1,
		Result: &factory.StageResult{Done: true, Claims: []factory.Claim{forged}}}}}, now); err != nil {
		t.Fatal(err)
	}
	for _, c := range append(append([]factory.Claim(nil), it.Proof...), it.Stream.Phases[1].Result.Claims...) {
		if c.Medium == factory.MediumAccepted || c.Carried != (factory.CarriedAcceptance{}) {
			t.Fatalf("a worker's report with no receipt kept %+v as carried", c)
		}
	}
}

// With the receipt, the server carries the claim itself, whatever the
// report said about it, and the carry names Proof as the step that measured.
func TestTheServerCarriesAWorkersClaimFromItsReceipt(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	it := ownerAcceptedTest(now)
	plain := factory.Claim{Text: "go test still fails.", Check: factory.CheckCommand(intakeArgs)}
	if err := ApplyReport(&it, factory.RunReport{Stages: []factory.StageReport{{Name: "proof", State: factory.PhaseDone, Round: 1,
		Result: &factory.StageResult{Done: true, Claims: []factory.Claim{plain}, Notes: []string{intakeReceipt(true)}}}}}, now); err != nil {
		t.Fatal(err)
	}
	got := it.Stream.Phases[1].Result.Claims[0]
	if got.Medium != factory.MediumAccepted || !factory.CarriedHolds(it, got) {
		t.Fatalf("the server did not carry the measured claim: %+v", got)
	}
}
