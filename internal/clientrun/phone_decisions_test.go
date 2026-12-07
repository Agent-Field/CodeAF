package clientrun

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
)

type phoneDecisionFactory struct {
	appwire.Engine
	PhoneFactory
	decide func(phoneops.Batch) phoneops.Result
}

func (e phoneDecisionFactory) PhoneFactoryDecide(_ context.Context, batch phoneops.Batch) (phoneops.Result, error) {
	return e.decide(batch), nil
}

func TestQueuedPersonalFactorySendBackShowsItemStatusInHistory(t *testing.T) {
	g := newRig(t)
	grant := g.enroll(t, []string{"asks.list"}, clientproto.MethodDecision, clientproto.MethodWork)
	c := Client{ID: grant.Device, Ver: grant.Ver, Reads: grant.Reads, Methods: grant.Methods}
	listing, err := g.dir.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	read := func(method string, params any, out any) {
		t.Helper()
		reply := g.r.liveRead(c, listing, clientproto.LiveRequest{Method: method, Params: mustJSON(params)})
		if err := json.Unmarshal(reply.Result, out); reply.Error != "" || err != nil {
			t.Fatalf("%s: error %q, result %s (%v)", method, reply.Error, reply.Result, err)
		}
	}

	const note = "Add regression coverage."
	item := phoneops.Decision{
		ID: "job:4:decision", Revision: phonefeed.Revision("test gate"), Action: "reject_plan", Text: note,
	}
	for i, tc := range []struct{ key, state, reason string }{
		{"send-back-refused", "refused", "bad_input"},
		{"send-back-applied", "accepted", ""},
	} {
		call := g.queueCall(t, int64(i+1), clientproto.MethodDecision, g.s.Cert().DeviceID(),
			phoneops.Batch{Key: tc.key, Items: []phoneops.Decision{item}}, true, time.Minute)
		g.r.cfg.Engine = phoneDecisionFactory{Engine: g.e, decide: func(batch phoneops.Batch) phoneops.Result {
			if batch.Key == "" || batch.Key == tc.key || batch.NotAfter != call.NotAfter ||
				len(batch.Items) != 1 || batch.Items[0] != item {
				t.Fatalf("forwarded Factory batch: %+v", batch)
			}
			return phoneops.Result{State: "accepted", Items: []phoneops.Result{
				{ID: item.ID, State: tc.state, Reason: tc.reason},
			}}
		}}
		if err := g.r.Step(t.Context()); err != nil {
			t.Fatal(err)
		}
		var receipt phoneops.Result
		read("phone.receipt", map[string]string{"key": tc.key}, &receipt)
		if receipt.State != "accepted" || len(receipt.Items) != 1 || receipt.Items[0].ID != item.ID ||
			receipt.Items[0].State != tc.state || receipt.Items[0].Reason != tc.reason {
			t.Fatalf("%s receipt: %+v", tc.key, receipt)
		}
	}
	var history phoneops.HistoryPage
	read("phone.receipts", struct{}{}, &history)
	if len(history.Rows) != 2 ||
		history.Rows[0].Key != "send-back-applied" || history.Rows[0].State != "accepted" ||
		history.Rows[1].Key != "send-back-refused" || history.Rows[1].State != "refused" ||
		history.Rows[1].Reason != "bad_input" {
		t.Fatalf("Send back history: %+v", history.Rows)
	}
}

func TestPhoneDecisionQueueKeepsWinnerAndRejectsStaleRetry(t *testing.T) {
	for _, id := range []string{"approve", "crew:approve"} {
		t.Run(id, func(t *testing.T) {
			testPhoneDecisionQueueKeepsWinner(t, id)
		})
	}
}

func testPhoneDecisionQueueKeepsWinner(t *testing.T, id string) {
	t.Helper()
	g := newRig(t)
	ask := appwire.Ask{ID: id, Agent: chat, Options: []appwire.AskOption{{ID: "yes"}, {ID: "no"}}}
	g.e.asks = []appwire.Ask{ask}
	e := newScriptedEngine(g.e)
	g.r.cfg.Engine = e
	g.r.cfg.LocalChats = func() ([]string, bool) { return []string{chat}, true }
	enrollment := g.enroll(t, []string{"asks.list"}, clientproto.MethodDecision)
	g.r.cfg.PersonName = "Santosh"
	g.r.cfg.ClientLabel = func(id string) string {
		if id == enrollment.Device {
			return "iPhone"
		}
		return ""
	}
	item := phoneops.Decision{ID: chat + "/" + id, Action: "answer", Revision: personalDecisionRevision(ask), Option: "yes", Text: "ship this"}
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
	if len(stale.Items) != 1 || stale.Items[0].State != "stale" || stale.Items[0].Winner == nil || stale.Items[0].Winner.Option != "yes" || stale.Items[0].Winner.Actor != "Santosh · iPhone" || stale.Items[0].Winner.ActorID != enrollment.Device || len(e.answered) != 1 {
		t.Fatalf("stale: %+v answers=%v", stale, e.answered)
	}
	legacy := g.r.decisionMemo(item.ID)
	legacy.Winner.Actor = enrollment.Device
	legacy.Winner.ActorID = ""
	if err := g.r.saveDecisionMemo(item.ID, legacy); err != nil {
		t.Fatal(err)
	}
	fromDisk := send(4, "legacy-memo", item).Items[0].Winner
	if fromDisk == nil || fromDisk.Actor != "Santosh · iPhone" || fromDisk.ActorID != enrollment.Device {
		t.Fatalf("legacy winner: %+v", fromDisk)
	}
	// An already settled idempotency receipt can also carry the old field.
	legacyResult := stale
	legacyResult.Items[0].Winner = legacy.Winner
	if _, err := g.r.phoneJournal().Apply(enrollment.Device, "legacy-receipt", []byte("{}"), func() (phoneops.Result, error) {
		return legacyResult, nil
	}); err != nil {
		t.Fatal(err)
	}
	listing, err := g.dir.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	client := Client{ID: enrollment.Device, Methods: enrollment.Methods, Reads: enrollment.Reads}
	reply := g.r.liveRead(client, listing, clientproto.LiveRequest{Method: "phone.receipt", Params: json.RawMessage(`{"key":"legacy-receipt"}`)})
	var result phoneops.Result
	if err := json.Unmarshal(reply.Result, &result); err != nil || reply.Error != "" || len(result.Items) != 1 {
		t.Fatalf("receipt: %+v, %v", reply, err)
	}
	if winner := result.Items[0].Winner; winner == nil || winner.Actor != "Santosh · iPhone" || winner.ActorID != enrollment.Device {
		t.Fatalf("receipt winner: %+v", winner)
	}

}
