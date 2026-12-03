package appwire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	afiwire "github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// fakeBrain records each call: the method, the scope and the params it got.
type fakeBrain struct {
	calls []string
	err   error
}

func (f *fakeBrain) hit(scope ab.Scope, name string, p any) error {
	f.calls = append(f.calls, fmt.Sprintf("%s %s %v", scope, name, p))
	return f.err
}

func (f *fakeBrain) Channels(_ context.Context, s ab.Scope, p afiwire.ChannelsListParams) (afiwire.ChannelsList, error) {
	return afiwire.ChannelsList{}, f.hit(s, "Channels", p)
}
func (f *fakeBrain) Channel(_ context.Context, s ab.Scope, id string) (afiwire.ChannelView, error) {
	return afiwire.ChannelView{}, f.hit(s, "Channel", id)
}
func (f *fakeBrain) ChannelAct(_ context.Context, s ab.Scope, p afiwire.ChannelActParams) (afiwire.ChannelRow, error) {
	return afiwire.ChannelRow{}, f.hit(s, "ChannelAct", p)
}
func (f *fakeBrain) ChannelDraft(_ context.Context, s ab.Scope, sentence string) (afiwire.Draft, error) {
	return afiwire.Draft{}, f.hit(s, "ChannelDraft", sentence)
}
func (f *fakeBrain) ChannelCreate(_ context.Context, s ab.Scope, d afiwire.Draft) (afiwire.ChannelRow, string, error) {
	return afiwire.ChannelRow{}, "auto-1", f.hit(s, "ChannelCreate", d.Name)
}
func (f *fakeBrain) ChannelSteer(_ context.Context, s ab.Scope, id, text string) (afiwire.ChannelRow, string, error) {
	return afiwire.ChannelRow{}, "now weekly", f.hit(s, "ChannelSteer", id+"/"+text)
}
func (f *fakeBrain) ChannelApprove(_ context.Context, s ab.Scope, p afiwire.ChannelApproveParams) (afiwire.ChannelRow, string, error) {
	return afiwire.ChannelRow{}, "budget $5", f.hit(s, "ChannelApprove", p)
}
func (f *fakeBrain) Threads(_ context.Context, s ab.Scope, p afiwire.ThreadsListParams) ([]afiwire.ThreadRow, error) {
	return nil, f.hit(s, "Threads", p)
}
func (f *fakeBrain) Thread(_ context.Context, s ab.Scope, id string) (afiwire.ThreadView, error) {
	return afiwire.ThreadView{}, f.hit(s, "Thread", id)
}
func (f *fakeBrain) ThreadAct(_ context.Context, s ab.Scope, p afiwire.ThreadActParams) (afiwire.ThreadRow, error) {
	return afiwire.ThreadRow{}, f.hit(s, "ThreadAct", p)
}
func (f *fakeBrain) ThreadReply(_ context.Context, s ab.Scope, id, text string) ([]ab.Post, error) {
	return nil, f.hit(s, "ThreadReply", id+"/"+text)
}
func (f *fakeBrain) AskAnswer(_ context.Context, s ab.Scope, p afiwire.AskAnswerParams) (afiwire.AskAnswered, error) {
	return afiwire.AskAnswered{}, f.hit(s, "AskAnswer", p)
}
func (f *fakeBrain) HomeItems(_ context.Context, s ab.Scope, p afiwire.HomeItemsParams) (afiwire.HomePage, error) {
	return afiwire.HomePage{}, f.hit(s, "HomeItems", p)
}
func (f *fakeBrain) HomeSend(_ context.Context, s ab.Scope, p afiwire.HomeSendParams) ([]afiwire.HomeItem, error) {
	return nil, f.hit(s, "HomeSend", p)
}
func (f *fakeBrain) WhatsNew(_ context.Context, s ab.Scope) ([]afiwire.HomeItem, error) {
	return nil, f.hit(s, "WhatsNew", "")
}
func (f *fakeBrain) Today(_ context.Context, s ab.Scope) (afiwire.Today, error) {
	return afiwire.Today{}, f.hit(s, "Today", "")
}
func (f *fakeBrain) Memory(_ context.Context, s ab.Scope) (memory.MemoryView, error) {
	return memory.MemoryView{}, f.hit(s, "Memory", "")
}
func (f *fakeBrain) MemoryEdit(_ context.Context, s ab.Scope, id, value string) (store.MemoryFact, error) {
	return store.MemoryFact{}, f.hit(s, "MemoryEdit", id+"/"+value)
}
func (f *fakeBrain) MemoryForget(_ context.Context, s ab.Scope, id string) error {
	return f.hit(s, "MemoryForget", id)
}
func (f *fakeBrain) Status(_ context.Context, s ab.Scope) (afiwire.Status, error) {
	return afiwire.Status{}, f.hit(s, "Status", "")
}

// brainEngine is an engine that hosts a brain, or reports it off.
type brainEngine struct {
	sendEngine
	brain afiwire.Brain
	on    bool
}

func (e *brainEngine) AfiBrain() (afiwire.Brain, bool) { return e.brain, e.on }

// afiCases is one valid call of every afi method and the call it must make.
var afiCases = []struct{ method, params, want string }{
	{"afi.channels.list", `{"unreadOnly":true}`, "personal Channels {true}"},
	{"afi.channel.get", `{"id":"c1"}`, "personal Channel c1"},
	{"afi.channel.act", `{"id":"c1","rev":3,"act":"rename","name":"Money"}`, "personal ChannelAct {c1 3 rename Money 0}"},
	{"afi.channel.draft", `{"sentence":"watch AI news"}`, "personal ChannelDraft watch AI news"},
	{"afi.channel.create", `{"draft":{"sentence":"watch AI news","job":"watch","summary":"AI news","sources":[],"budgetUsd":1,"name":"AI news","quoteUsd":0.001}}`, "personal ChannelCreate AI news"},
	{"afi.channel.steer", `{"id":"c1","text":"weekly please"}`, "personal ChannelSteer c1/weekly please"},
	{"afi.channel.approve", `{"id":"c1","pendingId":"p1","approve":true}`, "personal ChannelApprove {c1 p1 true}"},
	{"afi.threads.list", `{"channel":"c1","states":["open"],"includeDone":true}`, "personal Threads {c1 [open] true}"},
	{"afi.thread.get", `{"id":"t1"}`, "personal Thread t1"},
	{"afi.thread.act", `{"id":"t1","rev":2,"act":"move","channel":"c2"}`, "personal ThreadAct {t1 2 move c2 0}"},
	{"afi.thread.reply", `{"id":"t1","text":"what now?"}`, "personal ThreadReply t1/what now?"},
	{"afi.ask.answer", `{"askId":"a1","answer":"yes","always":true}`, "personal AskAnswer {a1 yes true}"},
	{"afi.home.items", `{"afterSeq":4,"limit":20}`, "personal HomeItems {4 0 20}"},
	{"afi.home.send", `{"text":"hi","quotedThreadId":"t1"}`, "personal HomeSend {hi t1}"},
	{"afi.home.whats_new", `{}`, "personal WhatsNew "},
	{"afi.today.threads", `{}`, "personal Today "},
	{"afi.brain.memory.list", `{}`, "personal Memory "},
	{"afi.brain.memory.edit", `{"id":"f1","value":"Dot"}`, "personal MemoryEdit f1/Dot"},
	{"afi.brain.memory.forget", `{"id":"f1"}`, "personal MemoryForget f1"},
	{"afi.brain.status", `{}`, "personal Status "},
}

// EVERY AFI METHOD REACHES THE BRAIN ONCE, IN THE PERSONAL SCOPE, with the
// params it was sent.
func TestAfiBrainMethodsRouteToTheBrainInThePersonalScope(t *testing.T) {
	if len(afiCases) != 20 {
		t.Fatalf("%d cases, the wire has 20 methods", len(afiCases))
	}
	for _, c := range afiCases {
		brain := &fakeBrain{}
		m, ok := methods[c.method]
		if !ok {
			t.Errorf("%s is not served", c.method)
			continue
		}
		out, err := m.call(&brainEngine{brain: brain, on: true}, json.RawMessage(c.params))
		if err != nil {
			t.Errorf("%s: %v", c.method, err)
			continue
		}
		if len(brain.calls) != 1 || brain.calls[0] != c.want {
			t.Errorf("%s: calls %q, want %q", c.method, brain.calls, c.want)
		}
		if _, err := json.Marshal(out); err != nil {
			t.Errorf("%s: answer does not encode: %v", c.method, err)
		}
	}
}

// A STORE'S REFUSAL IS THE WIRE'S: missing or another scope's row is
// not_found and an old revision is stale, wrapped or not.
func TestAfiBrainErrorsMapToWireCodes(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{store.ErrNotFound, CodeNotFound},
		{fmt.Errorf("thread t1: %w", store.ErrNotFound), CodeNotFound},
		{store.ErrStale, CodeStale},
		{fmt.Errorf("channel c1: %w", store.ErrStale), CodeStale},
	} {
		for _, c := range afiCases {
			_, err := methods[c.method].call(&brainEngine{brain: &fakeBrain{err: tc.err}, on: true}, json.RawMessage(c.params))
			if codeOf(err) != tc.code {
				t.Errorf("%s with %v: code %q, want %q", c.method, tc.err, codeOf(err), tc.code)
			}
		}
	}
}

// approvalWait and nameClash are the brain's typed refusals as the wire
// carries them.
type approvalWait struct{ d afiwire.ApprovalNeeded }

func (e approvalWait) Error() string                          { return "afibrain: that change needs your approval: x" }
func (e approvalWait) NeedsApproval() afiwire.ApprovalNeeded { return e.d }

type nameClash struct {
	n     afiwire.NameTaken
	taken bool
}

func (e nameClash) Error() string                          { return "afibrain: #news already exists" }
func (e nameClash) NameTaken() (afiwire.NameTaken, bool) { return e.n, e.taken }

// A STEER THAT WAITS AND A TAKEN NAME ARE TYPED: the app reads their detail,
// never their text.
func TestAfiBrainTypedRefusalsCarryTheirDetail(t *testing.T) {
	wait := afiwire.ApprovalNeeded{PendingID: "p1", Why: "it would raise the budget", Proposed: ab.AgentJob{BudgetUSD: 5}, Change: "Raise the budget of #news to $5 a month?"}
	_, err := methods["afi.channel.steer"].call(&brainEngine{brain: &fakeBrain{err: fmt.Errorf("steer: %w", approvalWait{wait})}, on: true}, json.RawMessage(`{"id":"c1","text":"$5"}`))
	var we *Error
	if codeOf(err) != CodeNeedsApproval || !errors.As(err, &we) || !reflect.DeepEqual(we.Detail, wait) {
		t.Fatalf("needs approval: %#v", err)
	}
	clash := afiwire.NameTaken{Taken: "news", Suggestions: []string{"ainews", "mynews"}}
	for _, m := range []struct{ method, params string }{
		{"afi.channel.draft", `{"sentence":"watch AI news"}`},
		{"afi.channel.create", `{"draft":{"sentence":"watch AI news","job":"watch","summary":"AI news","sources":[],"budgetUsd":1,"name":"news","quoteUsd":0.001}}`},
	} {
		_, err := methods[m.method].call(&brainEngine{brain: &fakeBrain{err: nameClash{clash, true}}, on: true}, json.RawMessage(m.params))
		var ce *Error
		if codeOf(err) != CodeNameTaken || !errors.As(err, &ce) || !reflect.DeepEqual(ce.Detail, clash) {
			t.Fatalf("%s name taken: %#v", m.method, err)
		}
	}
	_, err = methods["afi.channel.draft"].call(&brainEngine{brain: &fakeBrain{err: nameClash{taken: false}}, on: true}, json.RawMessage(`{"sentence":"x"}`))
	if codeOf(err) == CodeNameTaken {
		t.Fatalf("a badly shaped name is not taken: %v", err)
	}
}

// BAD PARAMS NEVER REACH THE BRAIN.
func TestAfiBrainRefusesBadParamsBeforeTheBrain(t *testing.T) {
	long := strings.Repeat("x", ActionTextMax+1)
	for _, c := range []struct{ method, params string }{
		{"afi.channel.get", `{}`},
		{"afi.channel.act", `{"id":"c1","act":"rename","name":"x"}`},
		{"afi.channel.act", `{"id":"c1","rev":1,"act":"explode"}`},
		{"afi.channel.act", `{"id":"c1","rev":1,"act":"rename"}`},
		{"afi.channel.draft", `{"sentence":"  "}`},
		{"afi.channel.draft", `{"sentence":"` + long + `"}`},
		{"afi.channel.create", `{"draft":{"sentence":"x"}}`},
		{"afi.channel.steer", `{"id":"c1"}`},
		{"afi.channel.approve", `{"id":"c1"}`},
		{"afi.channel.approve", `{"pendingId":"p1","approve":true}`},
		{"afi.threads.list", `{"states":[""]}`},
		{"afi.thread.get", `{"id":" "}`},
		{"afi.thread.act", `{"id":"t1","rev":1,"act":"move"}`},
		{"afi.thread.act", `{"id":"t1","rev":0,"act":"resolve"}`},
		{"afi.thread.act", `{"id":"t1","rev":1,"act":"pin"}`},
		{"afi.thread.reply", `{"id":"t1","text":""}`},
		{"afi.ask.answer", `{"askId":"a1"}`},
		{"afi.home.items", `{"limit":-1}`},
		{"afi.home.items", `{"afterSeq":-2}`},
		{"afi.home.send", `{"text":"bad\u0007"}`},
		{"afi.brain.memory.edit", `{"id":"f1","value":""}`},
		{"afi.brain.memory.forget", `{}`},
		{"afi.channel.get", `{"id":1}`},
	} {
		brain := &fakeBrain{}
		_, err := methods[c.method].call(&brainEngine{brain: brain, on: true}, json.RawMessage(c.params))
		if codeOf(err) != CodeBadParams {
			t.Errorf("%s %s: code %q (%v), want bad_params", c.method, c.params, codeOf(err), err)
		}
		if len(brain.calls) != 0 {
			t.Errorf("%s %s reached the brain", c.method, c.params)
		}
	}
}

// WITHOUT A BRAIN THERE IS NO FEATURE AND EVERY METHOD IS REFUSED: an engine
// that cannot host one, and one whose brain is off.
func TestAfiBrainIsRefusedAndUnadvertisedWithoutTheBrain(t *testing.T) {
	off := &brainEngine{brain: &fakeBrain{}, on: false}
	for _, e := range []Engine{&sendEngine{}, off} {
		for _, c := range afiCases {
			if _, err := methods[c.method].call(e, json.RawMessage(c.params)); codeOf(err) != CodeUnknownMethod {
				t.Errorf("%T %s: code %q, want unknown_method", e, c.method, codeOf(err))
			}
		}
		if got := withAfiTopicsFeature(Hello{}, e).Features; len(got) != 0 {
			t.Errorf("%T advertised %v", e, got)
		}
	}
	if len(off.brain.(*fakeBrain).calls) != 0 {
		t.Fatal("an off brain was called")
	}
	on := withAfiTopicsFeature(Hello{}, &brainEngine{brain: &fakeBrain{}, on: true}).Features
	if len(on) != 1 || on[0] != afiwire.Feature {
		t.Fatalf("features %v, want [%s]", on, afiwire.Feature)
	}
}

// THE SCHEMA NAMES EACH AFI SHAPE ONCE: no afi type shares its definition
// name with another type the wire reaches, which would make the generated
// schema describe one with the other's fields.
func TestAfiBrainShapesHaveTheirOwnSchemaNames(t *testing.T) {
	seen := map[string]reflect.Type{}
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || t == timeType {
			return
		}
		if t.Name() != "" {
			name := schemaName(t)
			if other, ok := seen[name]; ok {
				if other != t && (strings.Contains(t.PkgPath(), "afibrain") || strings.Contains(other.PkgPath(), "afibrain")) {
					panic(fmt.Sprintf("schema name %s is both %s and %s", name, other.PkgPath(), t.PkgPath()))
				}
				return
			}
			seen[name] = t
		}
		for i := 0; i < t.NumField(); i++ {
			walk(t.Field(i).Type)
		}
	}
	defer func() {
		if r := recover(); r != nil {
			t.Fatal(r)
		}
	}()
	for _, m := range methods {
		walk(m.result)
	}
	// And the generated schema keeps the two Refs apart.
	defs := Schema()["$defs"].(map[string]any)
	ref, _ := defs["afibrain.wire.Ref"].(map[string]any)
	seg, _ := defs["afibrain.Ref"].(map[string]any)
	if ref == nil || seg == nil || ref["properties"].(map[string]any)["name"] == nil || seg["properties"].(map[string]any)["kind"] == nil {
		t.Fatalf("afi refs are not their own definitions: %v / %v", ref, seg)
	}
}
