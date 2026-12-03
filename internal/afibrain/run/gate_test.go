package run

import (
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

const offerJSON = `{"kind":"money_offer","needs_you":true,"noise":false,"importance":1,"deadline":"2026-12-01T23:59:00-05:00","expires":"2026-12-01T23:59:00-05:00",
"topic":{"key":"offer:northwind","title":"Northwind offer","match":null},
"facts":[{"slot":"offer","value":"US$129 first year","confidence":0.9}],
"question":"Switch Northwind to the US$129 yearly plan?","options":["Switch","Stay monthly"],"recommended":"Stay monthly","confidence":0.9}`

// A bulk offer from a product you pay for reaches triage; the same mail
// from a stranger is dropped for free.
func TestStepKeepsABulkOfferFromAProductYouPayFor(t *testing.T) {
	bulk := map[string]string{"List-Unsubscribe": "<mailto:u@northwind.example>"}
	offer := func(ext string, at time.Time) ab.Signal {
		s := mail(ext, "Cyber Monday: Pro for US$129 your first year", "US$129 for the first year. Ends Tue 1 Dec 11:59 PM ET.", bulk, at)
		s.Actors = []string{"Northwind <offers@northwind.example>"}
		return s
	}

	stranger := newRig(t)
	stranger.model.answers["Cyber Monday"] = offerJSON
	stranger.src.push(offer("m-offer", t0))
	if res := stranger.step(); res.Dropped != 1 || len(stranger.model.calls) != 0 {
		t.Fatalf("a stranger's bulk offer: step %+v, model calls %v; want dropped for free", res, stranger.model.calls)
	}

	payer := newRig(t)
	payer.model.answers["Cyber Monday"] = offerJSON
	receipt := mail("m-receipt", "Your Northwind receipt", "Pro plan US$22.00. Paid with card ending 4242.", map[string]string{"Precedence": "bulk"}, t0.Add(-48*time.Hour))
	receipt.Actors = []string{"Northwind <billing@northwind.example>"}
	payer.src.push(receipt, offer("m-offer", t0))
	payer.step()
	var got bool
	for _, th := range payer.openThreads() {
		got = got || th.Key == "offer:northwind"
	}
	if !got {
		t.Fatalf("the offer on a product you pay for opened no thread; model calls %v", payer.model.calls)
	}
}
