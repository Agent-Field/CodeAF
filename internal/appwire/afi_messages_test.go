package appwire

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	afiwire "github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// fakeMessagesBrain is a brain that also serves afi.messages.
type fakeMessagesBrain struct {
	fakeBrain
}

func (f *fakeMessagesBrain) MessagesMeta(_ context.Context, s ab.Scope, conv string, ids []string) (map[string]afiwire.MessageMeta, error) {
	return nil, f.hit(s, "MessagesMeta", conv+" "+strings.Join(ids, ","))
}
func (f *fakeMessagesBrain) ChannelMessages(_ context.Context, s ab.Scope, p afiwire.ChannelMessagesParams) (afiwire.ChannelMessages, error) {
	return afiwire.ChannelMessages{}, f.hit(s, "ChannelMessages", fmt.Sprintf("%s %d", p.ID, p.Limit))
}
func (f *fakeMessagesBrain) ChannelPost(_ context.Context, s ab.Scope, p afiwire.ChannelPostParams) ([]afiwire.Message, error) {
	return []afiwire.Message{{ID: "m_1", Conv: "channel:" + p.ID, Author: "me"}}, f.hit(s, "ChannelPost", p.ID+"/"+p.Text)
}
func (f *fakeMessagesBrain) ThreadMessages(_ context.Context, s ab.Scope, p afiwire.ThreadMessagesParams) (afiwire.ThreadMessages, error) {
	return afiwire.ThreadMessages{}, f.hit(s, "ThreadMessages", p.Conv+" "+p.ParentID)
}
func (f *fakeMessagesBrain) MessageReply(_ context.Context, s ab.Scope, p afiwire.MessageReplyParams) ([]afiwire.Message, error) {
	return []afiwire.Message{{ID: "m_2", Conv: p.Conv, ParentID: p.ParentID, Author: "me"}}, f.hit(s, "MessageReply", fmt.Sprintf("%s %s %s %v %s", p.Conv, p.ParentID, p.Text, p.AlsoSend, p.ParentAuthor))
}
func (f *fakeMessagesBrain) MessageQuote(_ context.Context, s ab.Scope, p afiwire.MessageQuoteParams) error {
	return f.hit(s, "MessageQuote", p.Conv+" "+p.MessageID+" "+p.Quote.Text)
}
func (f *fakeMessagesBrain) MessageReact(_ context.Context, s ab.Scope, p afiwire.MessageReactParams) (afiwire.MessageMeta, error) {
	return afiwire.MessageMeta{}, f.hit(s, "MessageReact", fmt.Sprintf("%s %s %s %v %s", p.Conv, p.MessageID, p.Emoji, p.On, p.MessageAuthor))
}
func (f *fakeMessagesBrain) MessageEdit(_ context.Context, s ab.Scope, p afiwire.MessageEditParams) (afiwire.Message, error) {
	return afiwire.Message{ID: p.ID, Conv: p.Conv, ParentID: "m_root"}, f.hit(s, "MessageEdit", p.Conv+" "+p.ID+" "+p.Text)
}
func (f *fakeMessagesBrain) MessageDelete(_ context.Context, s ab.Scope, p afiwire.MessageDeleteParams) error {
	return f.hit(s, "MessageDelete", p.Conv+" "+p.ID)
}
func (f *fakeMessagesBrain) ReactionMeanings(_ context.Context, s ab.Scope) ([]afiwire.ReactionMeaning, error) {
	return nil, f.hit(s, "ReactionMeanings", "")
}
func (f *fakeMessagesBrain) SetReactionMeaning(_ context.Context, s ab.Scope, p afiwire.ReactionMeaningParams) ([]afiwire.ReactionMeaning, error) {
	return nil, f.hit(s, "SetReactionMeaning", p.Emoji+" "+p.Meaning)
}
func (f *fakeMessagesBrain) ChannelSteered(_ context.Context, s ab.Scope, id, text, change string) error {
	return f.hit(s, "ChannelSteered", id+"/"+text+"/"+change)
}

// messagesEngine hosts a messages brain and records what it announces.
type messagesEngine struct {
	brainEngine
	changed []AfiMessagesChanged
}

func (e *messagesEngine) AfiMessagesChanged(ev AfiMessagesChanged) { e.changed = append(e.changed, ev) }

func newMessagesEngine(err error) (*messagesEngine, *fakeMessagesBrain) {
	b := &fakeMessagesBrain{fakeBrain: fakeBrain{err: err}}
	return &messagesEngine{brainEngine: brainEngine{brain: b, on: true}}, b
}

// afiMessageCases is one valid call of every afi.messages method, the call
// it must make and the change it announces ("" announces none).
var afiMessageCases = []struct{ method, params, want, changed string }{
	{"afi.messages.meta", `{"conv":"home","ids":["e1","client:c2"]}`, "personal MessagesMeta home e1,client:c2", ""},
	{"afi.channel.messages", `{"id":"c1","limit":20}`, "personal ChannelMessages c1 20", ""},
	{"afi.channel.post", `{"id":"c1","text":"status?"}`, "personal ChannelPost c1/status?", "channel:c1 m_1 "},
	{"afi.thread.messages", `{"conv":"channel:c1","parentId":"m_9"}`, "personal ThreadMessages channel:c1 m_9", ""},
	{"afi.message.reply", `{"conv":"home","parentId":"e1","text":"why?","alsoSend":true,"parentAuthor":"afi","parentText":"I'd wait."}`, "personal MessageReply home e1 why? true afi", "home m_2 e1"},
	{"afi.message.quote", `{"conv":"home","messageId":"client:c2","quote":{"messageId":"e1","text":"wait","start":2,"end":6,"author":"afi"}}`, "personal MessageQuote home client:c2 wait", "home client:c2 "},
	{"afi.message.react", `{"conv":"home","messageId":"e1","emoji":"👍","on":true,"messageAuthor":"afi"}`, "personal MessageReact home e1 👍 true afi", "home e1 "},
	{"afi.message.edit", `{"conv":"channel:c1","id":"m_3","text":"fixed"}`, "personal MessageEdit channel:c1 m_3 fixed", "channel:c1 m_3 m_root"},
	{"afi.message.delete", `{"conv":"channel:c1","id":"m_3"}`, "personal MessageDelete channel:c1 m_3", "channel:c1 m_3 "},
	{"afi.reactions.meanings", `{}`, "personal ReactionMeanings ", ""},
	{"afi.reactions.meanings.set", `{"emoji":"🙏","meaning":"confirm"}`, "personal SetReactionMeaning 🙏 confirm", ""},
}

func changedLine(evs []AfiMessagesChanged) string {
	if len(evs) == 0 {
		return ""
	}
	return evs[0].Conv + " " + evs[0].MessageID + " " + evs[0].ParentID
}

// EVERY AFI.MESSAGES METHOD REACHES THE BRAIN ONCE, IN THE PERSONAL SCOPE,
// AND EVERY WRITE TO A CONVERSATION ANNOUNCES afi.messages.changed.
func TestAfiMessagesMethodsRouteToTheBrainAndAnnounceChanges(t *testing.T) {
	for _, c := range afiMessageCases {
		e, brain := newMessagesEngine(nil)
		m, ok := methods[c.method]
		if !ok {
			t.Errorf("%s is not served", c.method)
			continue
		}
		out, err := m.call(e, json.RawMessage(c.params))
		if err != nil {
			t.Errorf("%s: %v", c.method, err)
			continue
		}
		if len(brain.calls) != 1 || brain.calls[0] != c.want {
			t.Errorf("%s: calls %q, want %q", c.method, brain.calls, c.want)
		}
		if got := changedLine(e.changed); got != c.changed || len(e.changed) > 1 {
			t.Errorf("%s: announced %q (%d), want %q", c.method, got, len(e.changed), c.changed)
		}
		raw, err := json.Marshal(out)
		if err != nil {
			t.Errorf("%s: answer does not encode: %v", c.method, err)
		}
		if strings.Contains(string(raw), "null") {
			t.Errorf("%s: answer has a null: %s", c.method, raw)
		}
	}
}

// A STEER, AND AN APPROVED CHANGE, JOIN THE CHANNEL'S MESSAGES and are
// announced; a refused approval adds nothing.
func TestAfiSteerAndApprovalJoinTheChannelStream(t *testing.T) {
	e, brain := newMessagesEngine(nil)
	if _, err := methods["afi.channel.steer"].call(e, json.RawMessage(`{"id":"c1","text":"weekly please"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := methods["afi.channel.approve"].call(e, json.RawMessage(`{"id":"c1","pendingId":"p1","approve":true}`)); err != nil {
		t.Fatal(err)
	}
	want := []string{"personal ChannelSteer c1/weekly please", "personal ChannelSteered c1/weekly please/now weekly",
		"personal ChannelApprove {c1 p1 true}", "personal ChannelSteered c1//budget $5"}
	if strings.Join(brain.calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls %q, want %q", brain.calls, want)
	}
	if len(e.changed) != 2 || e.changed[0].Conv != "channel:c1" {
		t.Fatalf("announced %+v", e.changed)
	}
	// A brain without messages still steers.
	plain := &brainEngine{brain: &fakeBrain{}, on: true}
	if _, err := methods["afi.channel.steer"].call(plain, json.RawMessage(`{"id":"c1","text":"weekly please"}`)); err != nil {
		t.Fatal(err)
	}
}

// A CHANGE TO SOMEONE ELSE'S MESSAGE IS FORBIDDEN; a missing one is
// not_found; neither announces anything.
func TestAfiMessagesRefusalsMapToWireCodes(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{{store.ErrNotYours, CodeForbidden}, {fmt.Errorf("m: %w", store.ErrNotFound), CodeNotFound}} {
		e, _ := newMessagesEngine(tc.err)
		_, err := methods["afi.message.edit"].call(e, json.RawMessage(`{"conv":"home","id":"m_1","text":"x"}`))
		if codeOf(err) != tc.code || len(e.changed) != 0 {
			t.Errorf("%v: code %q, announced %d", tc.err, codeOf(err), len(e.changed))
		}
	}
}

// BAD PARAMS NEVER REACH THE BRAIN.
func TestAfiMessagesRefusesBadParamsBeforeTheBrain(t *testing.T) {
	many := `"` + strings.Repeat(`x","`, afiMetaIDsMax) + `x"`
	for _, c := range []struct{ method, params string }{
		{"afi.messages.meta", `{"conv":"inbox","ids":["e1"]}`},
		{"afi.messages.meta", `{"conv":"channel:","ids":["e1"]}`},
		{"afi.messages.meta", `{"conv":"home","ids":[` + many + `]}`},
		{"afi.channel.messages", `{"id":"c1","limit":201}`},
		{"afi.channel.post", `{"id":"c1","text":" "}`},
		{"afi.channel.post", `{"id":"c1","text":"x","quote":{"messageId":"m_1","text":""}}`},
		{"afi.thread.messages", `{"conv":"home"}`},
		{"afi.message.reply", `{"conv":"home","parentId":"e1","text":"x","parentAuthor":"dana"}`},
		{"afi.message.quote", `{"conv":"home","messageId":"c1","quote":{"messageId":"e1","text":"x","start":5,"end":2}}`},
		{"afi.message.react", `{"conv":"home","messageId":"e1","emoji":"","on":true}`},
		{"afi.message.react", `{"conv":"home","messageId":"e1","emoji":"a b","on":true}`},
		{"afi.message.edit", `{"conv":"home","id":"m_1","text":""}`},
		{"afi.message.delete", `{"conv":"home"}`},
		{"afi.reactions.meanings.set", `{"emoji":"👍","meaning":"love"}`},
	} {
		e, brain := newMessagesEngine(nil)
		_, err := methods[c.method].call(e, json.RawMessage(c.params))
		if codeOf(err) != CodeBadParams {
			t.Errorf("%s %s: code %q (%v), want bad_params", c.method, c.params, codeOf(err), err)
		}
		if len(brain.calls) != 0 {
			t.Errorf("%s %s reached the brain", c.method, c.params)
		}
	}
}

// THE FEATURE RIDES WITH afi.topics, ON A BRAIN THAT SERVES MESSAGES; a
// brain without them refuses every method as unknown.
func TestAfiMessagesFeatureRidesWithTheBrain(t *testing.T) {
	e, _ := newMessagesEngine(nil)
	on := withAfiMessagesFeature(withAfiTopicsFeature(Hello{}, e), e).Features
	if len(on) != 2 || on[0] != afiwire.Feature || on[1] != afiwire.MessagesFeature {
		t.Fatalf("features %v", on)
	}
	plain := &brainEngine{brain: &fakeBrain{}, on: true}
	if got := withAfiMessagesFeature(Hello{}, plain).Features; len(got) != 0 {
		t.Fatalf("a brain without messages advertised %v", got)
	}
	off := &messagesEngine{brainEngine: brainEngine{brain: &fakeMessagesBrain{}, on: false}}
	if got := withAfiMessagesFeature(Hello{}, off).Features; len(got) != 0 {
		t.Fatalf("an off brain advertised %v", got)
	}
	for _, c := range afiMessageCases {
		if _, err := methods[c.method].call(plain, json.RawMessage(c.params)); codeOf(err) != CodeUnknownMethod {
			t.Errorf("%s on a brain without messages: %q", c.method, codeOf(err))
		}
	}
}
