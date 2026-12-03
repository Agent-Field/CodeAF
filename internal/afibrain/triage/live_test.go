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

// An expense paid with a card that asks nothing of anyone, and has no next
// step, no deadline and no question, is filed: it is done, never left
// waiting. A paid expense that asks something stays open.
func TestAPaidExpenseThatAsksNothingIsFiled(t *testing.T) {
	paid := `{"kind":"expense","needs_you":false,"importance":0,"topic":{"key":"k","title":"Tram pass €30","match":null},
"facts":[{"slot":"merchant","value":"City Tram","confidence":0.9},{"slot":"amount","value":"€30.00","confidence":0.9},{"slot":"card","value":"card ending 0007","confidence":0.9}],"confidence":0.9}`
	d := run(t, paid, cancelMail(), nil, nil)
	if d.Close != CloseResolved {
		t.Fatalf("close %q, notes %v; want the paid expense filed", d.Close, d.Notes)
	}
	asking := strings.Replace(paid, `"needs_you":false,`, `"needs_you":true,"question":"Business or personal?","options":["Business","Personal"],`, 1)
	if d := run(t, asking, cancelMail(), nil, nil); d.Close != "" {
		t.Fatalf("an expense with a question was filed: %+v", d)
	}
	unpaid := strings.Replace(paid, `,{"slot":"card","value":"card ending 0007","confidence":0.9}`, ``, 1)
	if d := run(t, unpaid, cancelMail(), nil, nil); d.Close != "" {
		t.Fatalf("an expense not yet paid was filed: %+v", d)
	}
}
