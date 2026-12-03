package run

import (
	"context"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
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

func filedReceiptJSON(name string) string {
	return `{"kind":"expense","needs_you":false,"noise":false,"importance":0,"topic":{"key":"expense:` + strings.ToLower(name) + `","title":"` + name + ` receipt","match":null},
"facts":[{"slot":"merchant","value":"` + name + `","confidence":0.9}],"close":"resolved","close_reason":"receipt filed","confidence":0.9}`
}

// Afi files a receipt: the thread resolves with a Result and folds. Filed
// receipts are still money history, so three of them earn #money, asked on
// an open money thread once there is one.
func TestStepFilesReceiptsAndStillEarnsTheChannel(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	for i, n := range []string{"Stripe", "AWS", "Figma"} {
		g.model.answers[n+" receipt"] = filedReceiptJSON(n)
		g.src.push(mail("m-"+n, "Your "+n+" receipt", "Paid.", nil, g.now.Add(time.Duration(i)*time.Minute)))
	}
	g.step()
	if n := len(g.openThreads()); n != 0 {
		t.Fatalf("%d filed receipts are still open", n)
	}
	all, err := g.st.ListTopics(ctx, ab.ScopePersonal, store.ListFilter{Class: ab.ClassCase, IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range all {
		posts, err := g.st.Posts(ctx, ab.ScopePersonal, th.ID, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		var result string
		for _, p := range posts {
			if p.Kind == ab.PostResult {
				result = ab.Plain(p.Item.Head)
			}
		}
		if th.State != ab.StateResolved || result == "" {
			t.Fatalf("%s: state %s, result %q; want resolved with a Result", th.Key, th.State, result)
		}
		if vs := voice.LintProse(result, voice.Update, voice.ProseContext{}); len(vs) > 0 {
			t.Fatalf("result %q fails the prose lint: %v", result, vs)
		}
	}
	if n := len(g.channelAsks()); n != 0 {
		t.Fatalf("a proposal was asked with no open thread to carry it: %d", n)
	}
	g.now = g.now.Add(time.Hour)
	g.model.answers["Uber trip"] = uberJSON
	g.src.push(mail("m-uber", "Your Sunday morning Uber trip", "Total C$23.40.", nil, g.now))
	g.step()
	asks := g.channelAsks()
	if len(asks) != 1 || !strings.Contains(asks[0].Question, "#money") {
		t.Fatalf("channel asks = %+v, want one #money proposal", asks)
	}
	anchor, err := g.st.GetTopic(ctx, ab.ScopePersonal, asks[0].TopicID)
	if err != nil || anchor.Key != "expense:uber-1129" {
		t.Fatalf("anchor %q (%v), want the open Uber thread", anchor.Key, err)
	}
}
