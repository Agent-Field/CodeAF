package clientrun

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/phoneops"
)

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
