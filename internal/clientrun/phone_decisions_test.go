package clientrun

import (
	"context"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/phoneops"
)

func TestPhoneDecisionQueueKeepsWinnerAndRejectsStaleRetry(t *testing.T) {
	g := newRig(t)
	ask := appwire.Ask{ID: "approve", Agent: chat, Options: []appwire.AskOption{{ID: "yes"}, {ID: "no"}}}
	g.e.asks = []appwire.Ask{ask}
	e := newScriptedEngine(g.e)
	g.r.cfg.Engine = e
	g.r.cfg.LocalChats = func() ([]string, bool) { return []string{chat}, true }
	enrollment := g.enroll(t, []string{"asks.list"}, clientproto.MethodDecision)
	item := phoneops.Decision{ID: chat + "/approve", Action: "answer", Revision: personalDecisionRevision(ask), Option: "yes", Text: "ship this"}
	target := g.s.Cert().DeviceID()
	send := func(n int64, key string, item phoneops.Decision) phoneops.Result {
		t.Helper()
		g.queueCall(t, n, clientproto.MethodDecision, target, phoneops.Batch{Key: key, Items: []phoneops.Decision{item}}, false, time.Minute)
		if err := g.r.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		got, err := g.r.phoneJournal().Read(enrollment.Device, key)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := send(1, "first", item)
	if len(first.Items) != 1 || first.Items[0].State != "accepted" {
		t.Fatalf("first: %+v", first)
	}
	same := send(2, "first", item)
	if len(same.Items) != 1 || same.Items[0].State != "accepted" || len(e.answered) != 1 {
		t.Fatalf("replay: %+v answers=%v", same, e.answered)
	}
	item.Option = "no"
	stale := send(3, "second", item)
	if len(stale.Items) != 1 || stale.Items[0].State != "stale" || stale.Items[0].Winner == nil || stale.Items[0].Winner.Option != "yes" || stale.Items[0].Winner.Actor != enrollment.Device || len(e.answered) != 1 {
		t.Fatalf("stale: %+v answers=%v", stale, e.answered)
	}
}
