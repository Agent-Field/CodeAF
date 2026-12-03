package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// afiSlice is a synthetic Dot week slice: the booking and its same-day
// cancellation, with their recorded triage (the cancellation's match is the
// booking's KEY, as the fixture records it).
const afiSlice = `{"t":"signal","at":"2026-11-24T09:00:00-05:00","signal":{"source":"gmail","externalId":"m-ac-confirm","version":"1","occurredAt":"2026-11-24T09:00:00-05:00","threadKey":"t-ac","actors":["Air Canada <confirmation@aircanada.example>"],"subject":"Your Air Canada booking confirmation · QXZ7KP","body":"Booking reference QXZ7KP.","headers":{}},"triage":{"kind":"travel","needs_you":false,"noise":false,"importance":1,"topic":{"key":"booking:QXZ7KP","title":"Boston trip","match":null},"facts":[{"slot":"booking","value":"QXZ7KP","confidence":0.9},{"slot":"status","value":"confirmed","confidence":0.9}],"question":null,"options":[],"recommended":null,"watch_ids":[],"reopen":false,"next":null,"confidence":0.9},"label":{"topic_key":"booking:QXZ7KP"}}
{"t":"signal","at":"2026-11-29T11:54:00-05:00","signal":{"source":"gmail","externalId":"m-ac-cancel","version":"1","occurredAt":"2026-11-29T11:54:00-05:00","threadKey":"t-ac","actors":["Air Canada <info@aircanada.example>"],"subject":"Your booking QXZ7KP has been cancelled","body":"Your booking QXZ7KP was cancelled.","headers":{}},"triage":{"kind":"travel","needs_you":true,"noise":false,"importance":3,"deadline":"2026-11-29T16:20:00-05:00","topic":{"key":"booking:QXZ7KP","title":"Boston trip","match":"booking:QXZ7KP"},"facts":[{"slot":"status","value":"cancelled","confidence":0.9}],"question":"Rebook on AC342 at 4:20 PM?","options":["Rebook AC342","Other options"],"recommended":"Rebook AC342","watch_ids":[],"reopen":false,"next":null,"confidence":0.9},"label":{"topic_key":"booking:QXZ7KP","needs_you":true}}
`

// wireModel is the host's quoted Completer in a test: it answers triage
// with a fixed JSON and records every call.
type wireModel struct {
	mu     sync.Mutex
	answer string
	reqs   []wire.TextRequest
}

func (m *wireModel) Text(_ context.Context, req wire.TextRequest) (string, float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reqs = append(m.reqs, req)
	return m.answer, 0.0003, nil
}

// triageRates prices the fake's calls at an invented model's rates.
func (m *wireModel) triageRates(context.Context) (triage.Rates, error) {
	return triage.Rates{Model: "vendor/model-a", InPerM: 0.05, OutPerM: 0.5}, nil
}

func (m *wireModel) calls() []wire.TextRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]wire.TextRequest(nil), m.reqs...)
}

// wireSource hands out its signals once.
type wireSource struct{ sigs []ab.Signal }

func (s *wireSource) Name() string { return ab.SourceGmail }
func (s *wireSource) Poll(_ context.Context, cursor string) ([]ab.Signal, string, error) {
	if cursor != "" {
		return nil, cursor, nil
	}
	return s.sigs, "1", nil
}

func afiWireStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// THE WIRED HOST RUNS END TO END: with the real factories, a replayed slice
// becomes threads the desk reads through afi.threads.list, the hello gate
// reports the brain, and the brain's Status reads the runner's meter.
func TestAfiWiredHostReplaysASliceIntoThreadsOnAppwire(t *testing.T) {
	if newAfiBrain == nil || newAfiRunner == nil {
		t.Fatal("the brain's factories are not wired")
	}
	path := filepath.Join(t.TempDir(), "slice.jsonl")
	if err := os.WriteFile(path, []byte(afiSlice), 0o600); err != nil {
		t.Fatal(err)
	}
	toronto := time.FixedZone("EST", -5*3600)
	model := &wireModel{answer: "ok"}
	// The replay runs on the slice's own clock, fast: five days in well
	// under a second.
	o := afiTestOptions(t, map[string]string{afiReplayEnv: path, afiReplaySpeedEnv: "10000000"}, afiNoGoogle)
	o.Now = func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, toronto) }
	o.Loc, o.Completer = toronto, model
	h, err := startAfiHost(o)
	if err != nil || h == nil {
		t.Fatalf("host %v err %v", h, err)
	}
	defer h.Close()
	b := &appBackend{}
	b.afi.Store(h)
	if _, on := b.AfiBrain(); !on {
		t.Fatal("the wired brain is not reported, so hello would not offer afi.topics")
	}
	// The clock walks the slice; the cancellation pings once.
	var status wire.Status
	afiWaitFor(t, func() bool {
		out, err := appwire.Call(b, "afi.brain.status", json.RawMessage(`{}`))
		if err != nil {
			t.Fatalf("afi.brain.status: %v", err)
		}
		raw, _ := json.Marshal(out)
		_ = json.Unmarshal(raw, &status)
		return status.PingsToday == 1
	})
	if status.CapUSD != afiCapUSD || status.SpendTodayUSD <= 0 {
		t.Fatalf("status %+v: the brain does not read the runner's meter", status)
	}
	if want := time.Date(2026, 11, 29, 11, 54, 0, 0, toronto); status.ReplayAt == nil || !status.ReplayAt.Equal(want) {
		t.Fatalf("replayAt %v, want the slice's last line %v", status.ReplayAt, want)
	}
	out, err := appwire.Call(b, "afi.threads.list", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("afi.threads.list: %v", err)
	}
	raw, _ := json.Marshal(out)
	var got struct {
		Threads []wire.ThreadRow `json:"threads"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || len(got.Threads) != 1 {
		t.Fatalf("threads %s %v", raw, err)
	}
	if row := got.Threads[0]; row.Title != "Boston trip" || row.DeskGroup != wire.GroupNeedsYou {
		t.Fatalf("row %+v", row)
	}
	if len(model.calls()) != 0 {
		t.Fatalf("replay called the model for triage: %d calls", len(model.calls()))
	}
}

// A live replay (CODEAF_AFI_REPLAY_LIVE=1) plays the fixture's signals on its
// own clock but triages them through the host's quoted Completer, so a real
// model decides each line instead of the fixture's recorded answers.
func TestAfiWiredHostLiveReplayTriagesThroughTheHostCompleter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "slice.jsonl")
	if err := os.WriteFile(path, []byte(afiSlice), 0o600); err != nil {
		t.Fatal(err)
	}
	toronto := time.FixedZone("EST", -5*3600)
	model := &wireModel{answer: cancelAnswer}
	o := afiTestOptions(t, map[string]string{afiReplayEnv: path, afiReplaySpeedEnv: "10000000", afiReplayLiveEnv: "1"}, afiNoGoogle)
	o.Now = func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, toronto) }
	o.Loc, o.Completer = toronto, model
	h, err := startAfiHost(o)
	if err != nil || h == nil {
		t.Fatalf("host %v err %v", h, err)
	}
	defer h.Close()
	afiWaitFor(t, func() bool { return len(model.calls()) == 2 })
	for _, c := range model.calls() {
		if len(c.Schema) == 0 || !strings.Contains(c.User, "QXZ7KP") {
			t.Fatalf("a replayed line was not triaged by the host's model: %+v", c)
		}
	}
}

// The host's replay plays the fixture's person too: a user line (here the
// answer to the rebooking question) is played through the brain's own acts
// before the next step, as run.RunReplay plays it, so the week the engine
// shows is the week the fixture scripts.
func TestAfiWiredHostReplayPlaysTheFixturesUserActs(t *testing.T) {
	slice := afiSlice + `{"t":"user","at":"2026-11-29T12:15:00-05:00","act":"answer","topic_key":"booking:QXZ7KP","value":"Rebook AC342"}
{"t":"check","at":"2026-11-29T13:15:00-05:00","name":"after the answer","expect":{}}
`
	path := filepath.Join(t.TempDir(), "slice.jsonl")
	if err := os.WriteFile(path, []byte(slice), 0o600); err != nil {
		t.Fatal(err)
	}
	toronto := time.FixedZone("EST", -5*3600)
	o := afiTestOptions(t, map[string]string{afiReplayEnv: path, afiReplaySpeedEnv: "10000000"}, afiNoGoogle)
	o.Now = func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, toronto) }
	o.Loc, o.Completer = toronto, &wireModel{answer: "ok"}
	h, err := startAfiHost(o)
	if err != nil || h == nil {
		t.Fatalf("host %v err %v", h, err)
	}
	defer h.Close()
	ctx := context.Background()
	afiWaitFor(t, func() bool {
		topic, err := h.store.FindOpenByKey(ctx, ab.ScopePersonal, "booking:QXZ7KP")
		if err != nil {
			return false
		}
		asks, err := h.store.AsksOf(ctx, ab.ScopePersonal, topic.ID)
		if err != nil || len(asks) == 0 {
			return false
		}
		for _, a := range asks {
			if a.Open() {
				return false
			}
		}
		return true
	})
}

// cancelAnswer is a same-day cancellation's triage answer, as the host's
// Completer would return it.
const cancelAnswer = `{"kind":"travel","needs_you":true,"importance":3,"deadline":"2026-11-23T16:20:00-05:00","topic":{"key":"booking:B1","title":"Boston trip","match":null},
"facts":[{"slot":"status","value":"cancelled","confidence":0.9}],"question":"Rebook?","options":["Rebook","Other options"],"recommended":"Rebook","confidence":0.9}`

func cancelSignal(at time.Time) ab.Signal {
	return ab.Signal{Source: ab.SourceGmail, ExternalID: "m-b1", Version: "1", OccurredAt: at, ThreadKey: "m-b1",
		Actors: []string{"Air Desk <desk@air.example>"}, Subject: "Your booking B1 has been cancelled", Body: "Refund pending."}
}

// TRIAGE SPENDS THROUGH THE HOST'S QUOTED COMPLETER (the spend law): the
// live runner's model call is the host's wire.Completer, with a schema and
// an output bound.
func TestAfiWiredRunnerTriagesThroughTheHostCompleter(t *testing.T) {
	st := afiWireStore(t)
	toronto := time.FixedZone("EST", -5*3600)
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, toronto)
	model := &wireModel{answer: cancelAnswer}
	d := AfiDeps{Store: st, Completer: model, Sources: []ab.Source{&wireSource{sigs: []ab.Signal{cancelSignal(now)}}},
		Now: func() time.Time { return now }, Loc: toronto, CapUSD: afiCapUSD, Root: t.TempDir()}
	br, hw := newAfiBrain(d)
	runner, meter := newAfiRunner(d, hw)
	if runner == nil || meter == nil {
		t.Fatal("no runner")
	}
	res, err := runner.Step(context.Background(), ab.ScopePersonal, now)
	if err != nil || res.Created != 1 || res.Pings != 1 {
		t.Fatalf("step %+v %v", res, err)
	}
	calls := model.calls()
	if len(calls) != 1 || len(calls[0].Schema) == 0 || calls[0].MaxTokens <= 0 || !strings.Contains(calls[0].User, "B1") {
		t.Fatalf("triage calls %+v", calls)
	}
	if spent, _ := meter.SpentToday(context.Background(), ab.ScopePersonal, now); spent <= 0 {
		t.Fatal("the triage call's cost was not booked on the day")
	}
	rows, err := br.Threads(context.Background(), ab.ScopePersonal, wire.ThreadsListParams{})
	if err != nil || len(rows) != 1 || rows[0].Title != "Boston trip" {
		t.Fatalf("threads %+v %v", rows, err)
	}
}

// SHADOW MODE (CODEAF_AFI_SHADOW=1) reads and decides but reaches no one: a
// ping is only a would-have-pinged row, agent channels are off even with
// Orders, and each finished day leaves one line of counts in shadow.log.
func TestAfiShadowModeRecordsInsteadOfActing(t *testing.T) {
	if !afiShadow(func(k string) string { return map[string]string{afiShadowEnv: "1"}[k] }) || afiShadow(func(string) string { return "" }) {
		t.Fatal("the shadow switch does not read CODEAF_AFI_SHADOW=1")
	}
	st := afiWireStore(t)
	orders, err := automation.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = orders.Close() })
	toronto := time.FixedZone("EST", -5*3600)
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, toronto)
	root := t.TempDir()
	d := AfiDeps{Store: st, Completer: &wireModel{answer: cancelAnswer}, Sources: []ab.Source{&wireSource{sigs: []ab.Signal{cancelSignal(now)}}},
		Now: func() time.Time { return now }, Loc: toronto, CapUSD: afiCapUSD, Root: root, Shadow: true, Orders: orders}
	if jobs := newAfiAgents(d); jobs != nil {
		t.Fatal("shadow mode built agent channels")
	}
	_, hw := newAfiBrain(d)
	runner, _ := newAfiRunner(d, hw)
	if res, err := runner.Step(context.Background(), ab.ScopePersonal, now); err != nil || res.Pings != 1 {
		t.Fatalf("step %+v %v", res, err)
	}
	if n, err := st.WouldPingsOn(context.Background(), ab.ScopePersonal, "2026-11-23"); err != nil || n != 1 {
		t.Fatalf("would-have-pinged rows %d %v", n, err)
	}
	// The next day's first step writes the finished day's line.
	now = now.Add(24 * time.Hour)
	if _, err := runner.Step(context.Background(), ab.ScopePersonal, now); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(root, afiShadowLog)
	info, err := os.Stat(logPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("shadow.log %v %v", info, err)
	}
	raw, _ := os.ReadFile(logPath)
	if !strings.Contains(string(raw), "2026-11-23 topics=1 needs_you=1 would_ping=1 violations=0\n") || strings.Contains(string(raw), "Boston") {
		t.Fatalf("shadow.log = %q", raw)
	}
	// A third step the same day writes nothing more.
	if _, err := runner.Step(context.Background(), ab.ScopePersonal, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(logPath); string(again) != string(raw) {
		t.Fatalf("shadow.log grew within a day: %q", again)
	}
}

// AGENT CHANNELS ARE WIRED when the backend has its order store: the
// brain's ChannelDraft reaches agentjob instead of ErrNoAgents.
func TestAfiWiredAgentsDraftWithOrders(t *testing.T) {
	st := afiWireStore(t)
	orders, err := automation.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = orders.Close() })
	model := &wireModel{answer: `{"job":"post","summary":"AI news, 5 items","sources":[],"schedule":"0 8 * * 1-5","mayAlone":[],"budgetUsd":5,"name":"ainews","altNames":[]}`}
	d := AfiDeps{Store: st, Completer: model, Now: time.Now, Loc: time.UTC, Orders: orders}
	if jobs := newAfiAgents(AfiDeps{Store: st, Completer: model}); jobs != nil {
		t.Fatal("agent channels without an order store")
	}
	d.Agents = newAfiAgents(d)
	if d.Agents == nil {
		t.Fatal("no agent channels with an order store")
	}
	br, _ := newAfiBrain(d)
	if _, err := br.ChannelDraft(context.Background(), ab.ScopePersonal, "Every weekday at 8, post the top AI news"); errors.Is(err, brain.ErrNoAgents) {
		t.Fatal("ChannelDraft still says agent channels aren't available")
	}
	if len(model.calls()) != 1 {
		t.Fatalf("the draft made %d model calls, want 1 quoted call", len(model.calls()))
	}
}
