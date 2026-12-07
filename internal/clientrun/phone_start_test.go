package clientrun

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/phoneops"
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

type phoneStartFactoryEngine struct {
	phoneStartEngine
	PhoneFactory
	creates   int
	createErr error
}

func (e *phoneStartFactoryEngine) PhoneFactoryServing() bool { return e.createErr == nil }

func (e *phoneStartFactoryEngine) PhoneFactoryCreate(_ context.Context, p appwire.FactoryJobCreateParams) (int, error) {
	if p.Repo == "owner/repo" && p.Start == "backlog" && p.Key != "" {
		e.creates++
	}
	if e.createErr != nil {
		return 0, e.createErr
	}
	return 42, nil
}

func TestPhoneWorkStartKeepsV1RulesAndReplaysTypedJob(t *testing.T) {
	g := newRig(t)
	e := &phoneStartFactoryEngine{phoneStartEngine: phoneStartEngine{newScriptedEngine(g.e)}}
	g.r.cfg.Engine = e
	grant := g.enroll(t, []string{"agents.list"}, clientproto.MethodStart, clientproto.MethodWork)
	c := Client{ID: grant.Device, Ver: grant.Ver, Reads: grant.Reads, Methods: grant.Methods}
	listing, err := g.dir.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rules := g.r.liveRead(c, listing, clientproto.LiveRequest{Method: "phone.start.rules", Params: json.RawMessage(`{}`)})
	if rules.Error != "" || !strings.Contains(string(rules.Result), `"v":1`) || strings.Contains(string(rules.Result), "factory_job") {
		t.Fatalf("v1 rules changed: %+v", rules)
	}
	rules = g.r.liveRead(c, listing, clientproto.LiveRequest{Method: "phone.start.rules", Params: json.RawMessage(`{"v":2}`)})
	if rules.Error != "" || !strings.Contains(string(rules.Result), "factory_job") || !strings.Contains(string(rules.Result), "NT6") {
		t.Fatalf("v2 rules missing: %+v", rules)
	}
	start := clientproto.Start{Key: "draft-job", Kind: "factory_job", ContextID: "repo:owner/repo", Title: "Draft this", Prompt: "Check the failure"}
	reply := g.r.liveRead(c, listing, clientproto.LiveRequest{Method: "phone.start.quote", Params: mustJSON(start)})
	var q startQuoteReply
	if err := json.Unmarshal(reply.Result, &q); err != nil || reply.Error != "" || q.USD != 0 || q.Token == "" {
		t.Fatalf("backlog quote: %+v, %v", reply, err)
	}
	start.Quote = q.Token
	for number := int64(1); number <= 2; number++ {
		g.queueCall(t, number, clientproto.MethodStart, g.s.Cert().DeviceID(), start, false, time.Minute)
		if err := g.r.Step(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	got, err := g.r.phoneJournal().Read(c.ID, start.Key)
	if err != nil || got.State != "accepted" || got.Kind != "factory_job" || got.ID != "42" || e.creates != 1 {
		t.Fatalf("typed job: %+v, %v, makes=%d", got, err, e.creates)
	}
}

func TestPhoneBacklogStartRefusesWhenPersonalFactoryIsNotServing(t *testing.T) {
	g := newRig(t)
	engine := &phoneStartFactoryEngine{
		phoneStartEngine: phoneStartEngine{newScriptedEngine(g.e)},
		createErr:        appwire.Errorf("factory_not_serving", "Start Personal Factory on this computer to file a backlog job."),
	}
	g.r.cfg.Engine = engine
	grant := g.enroll(t, []string{"agents.list"}, clientproto.MethodStart, clientproto.MethodWork)
	client := Client{ID: grant.Device, Ver: grant.Ver, Reads: grant.Reads, Methods: grant.Methods}
	listing, err := g.dir.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rules := g.r.liveRead(client, listing, clientproto.LiveRequest{Method: "phone.start.rules", Params: json.RawMessage(`{"v":2}`)})
	var manifest struct{ Kinds []struct{ Kind string } }
	if rules.Error != "" || json.Unmarshal(rules.Result, &manifest) != nil {
		t.Fatalf("manifest: %+v %s", rules, rules.Result)
	}
	for _, kind := range manifest.Kinds {
		if kind.Kind == "factory_job" {
			t.Fatalf("a stopped Factory was advertised: %s", rules.Result)
		}
	}
	start := clientproto.Start{Key: "missing-factory", Kind: "factory_job", ContextID: "repo:owner/repo", Title: "Backlog job"}
	reply := g.r.liveRead(client, listing, clientproto.LiveRequest{Method: "phone.start.quote", Params: mustJSON(start)})
	var q startQuoteReply
	if err := json.Unmarshal(reply.Result, &q); err != nil || reply.Error != "" || q.Token == "" {
		t.Fatalf("backlog quote: %+v, %v", reply, err)
	}
	start.Quote = q.Token
	g.queueCall(t, 1, clientproto.MethodStart, g.s.Cert().DeviceID(), start, false, time.Minute)
	if err := g.r.Step(t.Context()); err != nil {
		t.Fatal(err)
	}
	reply = g.r.liveRead(client, listing, clientproto.LiveRequest{Method: "phone.receipt", Params: json.RawMessage(`{"key":"missing-factory"}`)})
	var receipt phoneops.Result
	if err := json.Unmarshal(reply.Result, &receipt); err != nil || reply.Error != "" ||
		receipt.Kind != "factory_job" || receipt.State != "refused" || receipt.Reason != "factory_not_serving" ||
		receipt.Message != "Start Personal Factory on this computer to file a backlog job." || receipt.ID != "" {
		t.Fatalf("backlog receipt: %+v (%s)", reply, reply.Result)
	}
}

func TestPhoneV2StartManifestRespectsDriveAndContextGrants(t *testing.T) {
	g := newRig(t)
	g.r.cfg.Engine = phoneStartEngine{newScriptedEngine(g.e)}
	grant := g.enroll(t, []string{"spend.today"}, clientproto.MethodStart)
	c := Client{ID: grant.Device, Ver: grant.Ver, Reads: grant.Reads, Methods: grant.Methods}
	listing, err := g.dir.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	drive := false
	g.r.cfg.Permit = func(string) (bool, bool) { return true, drive }
	read := func() []struct {
		Kind     string
		Contexts []string
	} {
		t.Helper()
		reply := g.r.liveRead(c, listing, clientproto.LiveRequest{Method: "phone.start.rules", Params: json.RawMessage(`{"v":2}`)})
		var manifest struct {
			Kinds []struct {
				Kind     string
				Contexts []string
			}
		}
		if err := json.Unmarshal(reply.Result, &manifest); reply.Error != "" || err != nil {
			t.Fatalf("manifest: %s (%s), %v", reply.Result, reply.Error, err)
		}
		return manifest.Kinds
	}
	if got := read(); len(got) != 0 {
		t.Errorf("Watch-only start kinds: %+v", got)
	}
	drive = true
	if got := read(); len(got) != 1 || got[0].Kind != "agent" || strings.Join(got[0].Contexts, ",") != "default" {
		t.Errorf("ungranted chat context advertised: %+v", got)
	}
}
