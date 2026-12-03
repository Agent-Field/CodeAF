package run

import (
	"testing"
	"time"
)

// Two mails about one booking that the model keyed differently are one
// case: the booking reference, the travel kind's identifying slot, joins
// them, whatever each mail's key or title says.
func TestOneBookingIsOneCaseWhateverItsKeys(t *testing.T) {
	g := newRig(t)
	g.model.answers["Booking confirmed"] = `{"kind":"travel","importance":1,"topic":{"key":"carrier-zk41p","title":"Lisbon trip","match":null},
"facts":[{"slot":"booking","value":"ZK41P","confidence":0.9},{"slot":"status","value":"confirmed","confidence":0.9}],"confidence":0.9}`
	g.model.answers["Seat change"] = `{"kind":"travel","importance":1,"topic":{"key":"flight-tp1350-seat","title":"Flight TP1350","match":null},
"facts":[{"slot":"booking","value":"zk 41p","confidence":0.9},{"slot":"status","value":"seat 22A","confidence":0.9}],"confidence":0.9}`
	g.src.push(mail("m-1", "Booking confirmed", "Ref ZK41P.", nil, g.now))
	g.step()
	g.src.push(mail("m-2", "Seat change on your flight", "Ref ZK 41P, seat 22A.", nil, g.now.Add(time.Hour)))
	g.step()
	open := g.openThreads()
	if len(open) != 1 {
		t.Fatalf("%d threads for one booking", len(open))
	}
	if f, ok := open[0].CurrentFact("status"); !ok || f.Value != "seat 22A" {
		t.Fatalf("status %+v", f)
	}
}
