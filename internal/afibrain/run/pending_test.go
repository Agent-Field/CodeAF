package run

import (
	"context"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

const chargeJSON = `{"kind":"expense","needs_you":false,"importance":0,"topic":{"key":"ride-2","title":"Ride US$18.40","match":null},
"facts":[{"slot":"merchant","value":"Ride Co","confidence":0.9},{"slot":"amount","value":"US$18.40","confidence":0.9},{"slot":"card","value":"card ending 0042","confidence":0.9}],"confidence":0.9}`

// AFI-ARCHITECTURE §14.8: a charge that asks nothing is filed when nothing
// shows a decision on it is pending, and stays open, asking nothing new,
// when the person said to decide each one.
func TestAChargeIsFiledUnlessYouSaidToDecideEachOne(t *testing.T) {
	g := newRig(t)
	g.model.answers["Ride receipt"] = chargeJSON
	g.src.push(mail("m-2", "Ride receipt", "We charged US$18.40 to card ending 0042.", nil, g.now))
	g.step()
	if n := len(g.openThreads()); n != 0 {
		t.Fatalf("%d open threads; a charge with no decision pending is filed", n)
	}

	g = newRig(t)
	if _, err := g.st.RecordPolicy(context.Background(), ab.ScopePersonal, memory.FilePolicy(ab.KindExpense, store.EffectAsk)); err != nil {
		t.Fatal(err)
	}
	g.now = g.now.Add(time.Hour)
	g.model.answers["Ride receipt"] = chargeJSON
	g.src.push(mail("m-2", "Ride receipt", "We charged US$18.40 to card ending 0042.", nil, g.now))
	g.step()
	kept := false
	for _, th := range g.openThreads() {
		if th.Key == "ride-2" {
			kept = true
		}
	}
	if !kept {
		t.Fatal("the charge was filed though you said to decide each one")
	}
	if asks, _ := g.st.OpenAsks(context.Background(), ab.ScopePersonal); len(asks) != 0 {
		t.Fatalf("a question was invented: %+v", asks)
	}
}
