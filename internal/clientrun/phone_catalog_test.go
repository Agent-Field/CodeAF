package clientrun

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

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
