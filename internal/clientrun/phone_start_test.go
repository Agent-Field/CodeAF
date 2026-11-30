package clientrun

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
)

type phoneStartEngine struct{ *scriptedEngine }

func (e phoneStartEngine) ListModels() ([]appwire.Model, error) {
	in, out := 1.0, 2.0
	return []appwire.Model{{ID: "model/test", PriceInPerM: &in, PriceOutPerM: &out}}, nil
}

func TestPhoneTypedStartBindsQuoteAndReplaysTheSameObject(t *testing.T) {
	g := newRig(t)
	e := phoneStartEngine{newScriptedEngine(g.e)}
	g.r.cfg.Engine = e
	g.r.cfg.LocalChats = func() ([]string, bool) { return []string{chat}, true }
	enrollment := g.enroll(t, []string{"agents.list"}, clientproto.MethodStart)
	client := Client{ID: enrollment.Device, Ver: enrollment.Ver, Methods: enrollment.Methods, Reads: enrollment.Reads}
	listing, err := g.dir.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	start := clientproto.Start{Key: "start-one", Kind: "agent", ContextID: "default", Prompt: "hello", Model: "model/test", Effort: "low"}
	quote := func(start clientproto.Start) startQuoteReply {
		t.Helper()
		reply := g.r.liveRead(client, listing, clientproto.LiveRequest{Method: "phone.start.quote", Params: mustJSON(start)})
		var q startQuoteReply
		if err := json.Unmarshal(reply.Result, &q); err != nil || reply.Error != "" {
			t.Fatalf("quote %+v %v", reply, err)
		}
		return q
	}
	q := quote(start)
	if q.Token == "" || q.USD <= 0 || quote(start).Token != q.Token {
		t.Fatalf("quote %+v", q)
	}
	start.Quote = q.Token
	target := g.s.Cert().DeviceID()
	for n := int64(1); n <= 2; n++ {
		g.queueCall(t, n, clientproto.MethodStart, target, start, false, time.Minute)
		if err := g.r.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	got, err := g.r.phoneJournal().Read(client.ID, start.Key)
	if err != nil || got.State != "accepted" || got.ID == "" || got.Kind != "agent" || len(e.creates) != 1 {
		t.Fatalf("receipt %+v %v creates=%+v", got, err, e.creates)
	}
	if a := e.creates[0]; a.Text != "hello" || a.Model != "model/test" || a.Effort != "low" {
		t.Fatalf("create %+v", a)
	}
	start.Key = "changed-key"
	g.queueCall(t, 3, clientproto.MethodStart, target, start, false, time.Minute)
	if err := g.r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, err := g.r.phoneJournal().Read(client.ID, start.Key); err != nil || got.Reason != "quote_mismatch" || len(e.creates) != 1 {
		t.Fatalf("changed quote %+v %v", got, err)
	}
}
