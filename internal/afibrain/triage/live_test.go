package triage

import (
	"strings"
	"testing"
)

// A live model's partial promise (no one it is owed to, or no one who
// owes it) is not a commitment the ledger can keep: disposal drops it and
// says so, instead of letting the write fail the whole step.
func TestAPromiseWithoutWhoOrToWhomIsDropped(t *testing.T) {
	for _, c := range []string{`{"by":"me","to":"","what":"send the deck"}`, `{"by":"","to":"@dana","what":"send the deck"}`} {
		d := run(t, `{"kind":"commitment","commitment":`+c+`,"facts":[],"confidence":0.8}`, cancelMail(), nil, nil)
		if d.Commitment != nil {
			t.Fatalf("%s kept as %+v", c, d.Commitment)
		}
		if !strings.Contains(strings.Join(d.Notes, ";"), "commitment") {
			t.Fatalf("%s dropped silently: notes %v", c, d.Notes)
		}
	}
}
