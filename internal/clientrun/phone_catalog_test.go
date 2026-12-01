package clientrun

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/knowledge"
)

type catalogPhoneEngine struct{ *scriptedEngine }

func (catalogPhoneEngine) KnowledgeSnapshot() (appwire.KnowledgeSnapshot, error) {
	return appwire.KnowledgeSnapshot{
		Collections: []knowledge.Collection{{ID: "docs", Title: "Docs"}},
		Pages:       []appwire.KnowledgeHead{{ID: "page", Collection: "docs", Title: "Guide"}, {ID: "draft", Draft: true}},
	}, nil
}

func (catalogPhoneEngine) KnowledgeSearch(string, int) ([]appwire.KnowledgeSearchHit, error) {
	return []appwire.KnowledgeSearchHit{{ID: "draft", Title: "Draft only"}, {ID: "page", Title: "Guide", Snippet: "Library words"}}, nil
}

func (catalogPhoneEngine) Roles() ([]appwire.Role, error) {
	return []appwire.Role{{ID: "review", Name: "Reviewer", Instructions: "Review the changes", Copies: []appwire.RoleCopy{{Agent: "private-chat"}}}}, nil
}

func (catalogPhoneEngine) SkillCatalog() ([]appwire.SkillCatalogRow, error) {
	return []appwire.SkillCatalogRow{{Name: "review", Description: "Review skill", Source: "/private/path"}}, nil
}

func (catalogPhoneEngine) KnowledgeRead(id string) (knowledge.PageDetail, error) {
	return knowledge.PageDetail{Page: knowledge.Page{ID: id, Title: "Guide", Draft: id == "draft"}, EditableMarkdown: "## Guide\n\nLibrary words"}, nil
}

func (catalogPhoneEngine) PhoneFactoryRunners(context.Context) (api.Runners, error) {
	return api.Runners{Runners: []api.Runner{{ID: "studio", Name: "Studio", Slots: 2, Jobs: []int{42}, State: "busy", Checkouts: []api.Checkout{{Path: "/private/checkout"}}}}}, nil
}

func TestPhoneCatalogReadsRequireSignedGrantAndWatch(t *testing.T) {
	g := newRig(t)
	g.r.cfg.Engine = catalogPhoneEngine{newScriptedEngine(g.e)}
	grant := g.enroll(t, []string{"phone.library"}, clientproto.MethodWork)
	c := Client{ID: grant.Device, Ver: grant.Ver, Reads: grant.Reads, Methods: grant.Methods}
	listing, err := g.dir.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	watch := true
	g.r.cfg.Permit = func(string) (bool, bool) { return watch, false }
	read := func(method, params string) clientproto.LiveReply {
		return g.r.liveRead(c, listing, clientproto.LiveRequest{Method: method, Params: json.RawMessage(params)})
	}
	if got := read("phone.capabilities", "{}"); !strings.Contains(string(got.Result), `"phone.library"`) || !strings.Contains(string(got.Result), `"phone.runners"`) {
		t.Errorf("capabilities: %s", got.Result)
	}
	for _, tc := range []struct{ method, params, contains, excludes, reason string }{
		{"phone.library", "{}", `"title":"Docs"`, "EditableMarkdown", ""},
		{"phone.library", `{"collection":"docs"}`, `"title":"Guide"`, `"draft"`, ""},
		{"phone.library", `{"id":"page"}`, "Library words", "claim_details", ""},
		{"phone.library", `{"id":"draft"}`, "", "", "not_found"},
		{"phone.library.search", `{"query":"words"}`, "Library words", "Draft only", ""},
		{"phone.roles", "{}", `"name":"Reviewer"`, "private-chat", ""},
		{"phone.roles", `{"id":"review"}`, "Review the changes", "private-chat", ""},
		{"phone.skills", `{"id":"review"}`, "Review skill", "/private/path", ""},
		{"phone.runners", "{}", `"jobs":[42]`, "/private/checkout", ""},
		{"phone.runners", `{"id":"studio"}`, `"name":"Studio"`, "/private/checkout", ""},
		{"phone.runners", `{"id":"unlisted"}`, "", "", "not_found"},
	} {
		got := read(tc.method, tc.params)
		if got.Error != tc.reason || (tc.contains != "" && !strings.Contains(string(got.Result), tc.contains)) ||
			(tc.excludes != "" && strings.Contains(string(got.Result), tc.excludes)) {
			t.Errorf("%s %s: error=%s result=%s", tc.method, tc.params, got.Error, got.Result)
		}
	}
	c.Reads = []string{"agents.list"}
	c.Methods = nil
	for _, method := range []string{"phone.library", "phone.runners"} {
		if got := read(method, "{}"); got.Error != "method_denied" {
			t.Errorf("%s without grant: %+v", method, got)
		}
	}
	c.Reads, c.Methods = grant.Reads, grant.Methods
	watch = false
	if got := read("phone.library", "{}"); got.Error != "watch_denied" {
		t.Errorf("Library without Watch: %+v", got)
	}
}

type standingPhoneEngine struct {
	*scriptedEngine
	revoked bool
}

func (e *standingPhoneEngine) Rules() ([]appwire.Rule, error) {
	at := time.Date(2026, 11, 30, 22, 0, 0, 0, time.UTC)
	rows := []appwire.Rule{{ID: "tool:manual", Kind: "tool", Tool: "manual", Action: "allow"}}
	if !e.revoked {
		rows = append(rows, appwire.Rule{ID: "tool:read", Kind: "tool", Tool: "read", Action: "allow", AnsweredAt: &at})
	}
	return rows, nil
}

func (e *standingPhoneEngine) RevokePhoneStanding(id string, at time.Time) error {
	if id != "tool:read" || at.Format(time.RFC3339Nano) != "2026-11-30T22:00:00Z" || e.revoked {
		return appwire.Errorf(appwire.CodeConflict, "stale")
	}
	e.revoked = true
	return nil
}

func TestPhoneStandingAllowsRevokesOnlyTheReadRevision(t *testing.T) {
	g := newRig(t)
	engine := &standingPhoneEngine{scriptedEngine: newScriptedEngine(g.e)}
	g.r.cfg.Engine = engine
	grant := g.enroll(t, []string{"phone.standing"}, clientproto.MethodWork)
	c := Client{ID: grant.Device, Ver: grant.Ver, Reads: grant.Reads, Methods: grant.Methods}
	listing, err := g.dir.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	read := func(method, params string) clientproto.LiveReply {
		return g.r.liveRead(c, listing, clientproto.LiveRequest{Method: method, Params: json.RawMessage(params)})
	}
	reply := read("phone.standing", "{}")
	if reply.Error != "" || !strings.Contains(string(reply.Result), "tool:read") || strings.Contains(string(reply.Result), "tool:manual") {
		t.Fatalf("standing read: %+v %s", reply, reply.Result)
	}
	for i, revision := range []string{"2026-11-30T21:00:00Z", "2026-11-30T22:00:00Z"} {
		key := "revoke-" + revision
		g.queueCall(t, int64(i+1), clientproto.MethodWork, g.s.Cert().DeviceID(), map[string]string{
			"key": key, "kind": "standing_grant", "id": "tool:read", "action": "revoke", "revision": revision,
		}, false, time.Minute)
		if err := g.r.Step(t.Context()); err != nil {
			t.Fatal(err)
		}
		reply = read("phone.receipt", `{"key":"`+key+`"}`)
		if reply.Error != "" || i == 0 && (!strings.Contains(string(reply.Result), "stale") || engine.revoked) ||
			i == 1 && (!strings.Contains(string(reply.Result), "accepted") || !engine.revoked) {
			t.Fatalf("receipt for %s: %+v %s", revision, reply, reply.Result)
		}
	}
	history := read("phone.receipts", `{"limit":1}`)
	var page struct {
		Rows []struct {
			Key    string
			Method string
			State  string
		}
		Next string
	}
	if history.Error != "" || json.Unmarshal(history.Result, &page) != nil || len(page.Rows) != 1 ||
		page.Rows[0].Key != "revoke-2026-11-30T22:00:00Z" || page.Rows[0].Method != "phone.work" || page.Next == "" {
		t.Fatalf("first receipt page: %+v %s", history, history.Result)
	}
	history = read("phone.receipts", `{"limit":1,"cursor":"`+page.Next+`"}`)
	page.Next = ""
	if history.Error != "" || json.Unmarshal(history.Result, &page) != nil || len(page.Rows) != 1 ||
		page.Rows[0].Key != "revoke-2026-11-30T21:00:00Z" || page.Next != "" {
		t.Fatalf("second receipt page: %+v %s", history, history.Result)
	}

}

func (catalogPhoneEngine) QuotePhoneAside(_ context.Context, _, input string) (float64, string, error) {
	if !strings.Contains(input, "Library words") {
		panic("quote lost its selected page")
	}
	return .01, "test-route", nil
}

func (catalogPhoneEngine) AnswerPhoneAside(_ context.Context, _, input string, estimate float64, route string) (string, float64, error) {
	if !strings.Contains(input, "What is in this guide?") || estimate != .01 || route != "test-route" {
		panic("answer lost its quoted evidence or model route")
	}
	return "It contains Library words.", .005, nil
}

func TestPhoneLibraryAnswerPricesTheSelectedPublishedPage(t *testing.T) {
	g := newRig(t)
	g.r.cfg.Engine = catalogPhoneEngine{newScriptedEngine(g.e)}
	grant := g.enroll(t, []string{"phone.library"}, clientproto.MethodAside)
	c := Client{ID: grant.Device, Ver: grant.Ver, Reads: grant.Reads, Methods: grant.Methods}
	listing, err := g.dir.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, params string) clientproto.LiveReply {
		return g.r.liveRead(c, listing, clientproto.LiveRequest{Method: method, Params: json.RawMessage(params)})
	}
	reply := call("phone.library", `{"id":"page"}`)
	var page struct{ Revision string }
	if reply.Error != "" || json.Unmarshal(reply.Result, &page) != nil || page.Revision == "" {
		t.Fatalf("page: %+v %s", reply, reply.Result)
	}
	reply = call("phone.library.ask.quote", `{"page_id":"page","revision":"`+page.Revision+`","question":"What is in this guide?","model":"test/model"}`)
	var quote struct {
		Token string
		USD   float64
	}
	if reply.Error != "" || json.Unmarshal(reply.Result, &quote) != nil || quote.Token == "" || quote.USD != .01 {
		t.Fatalf("quote: %+v %s", reply, reply.Result)
	}
	g.queueCall(t, 1, clientproto.MethodAside, g.s.Cert().DeviceID(), map[string]string{"key": "library-answer", "token": quote.Token}, false, time.Minute)
	if err := g.r.Step(t.Context()); err != nil {
		t.Fatal(err)
	}
	reply = call("phone.receipt", `{"key":"library-answer"}`)
	if reply.Error != "" || !strings.Contains(string(reply.Result), `"kind":"library_answer"`) ||
		!strings.Contains(string(reply.Result), "It contains Library words.") {
		t.Fatalf("answer: %+v %s", reply, reply.Result)
	}
	c.Reads = []string{"agents.list"}
	if reply := call("phone.receipt", `{"key":"library-answer"}`); reply.Error != "method_denied" {
		t.Fatalf("answer survived grant removal: %+v", reply)
	}
}
