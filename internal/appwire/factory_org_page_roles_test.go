package appwire

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A PERSON'S SUGGESTED EDIT IS ONE FIXED REQUEST: the page's own path, and
// the fields the route takes and nothing more. One that cannot be kept
// never leaves.
func TestOrgPageSuggestBuildsOneRequest(t *testing.T) {
	const conn = `"connection":"c1"`
	e := &orgAccessEngine{}
	params := `{` + conn + `,"id":"ws_1","page":"pg_2","why":" second build ","base_version":3,` +
		`"edits":[{"find":"café build","replace":"second café build"},{"find":"Friday","replace":"","why":" shut "}]}`
	if _, err := methods["factory.org_workstream_page_suggest"].call(e, json.RawMessage(params)); err != nil {
		t.Fatal(err)
	}
	want := OrgRequest{Method: http.MethodPost, Path: "/v1/workstreams/ws_1/pages/pg_2/suggestions", Body: api.PageSuggestionNew{
		Why: "second build", BaseVersion: 3, Edits: []api.PageSuggestionEdit{{Find: "café build", Replace: "second café build"}, {Find: "Friday", Why: "shut"}}}}
	if len(e.got) != 1 || !reflect.DeepEqual(e.got[0], want) {
		t.Fatalf("built %+v, want %+v", e.got, want)
	}
	for _, bad := range []string{
		`{` + conn + `,"id":"ws_1","page":"pg_2","edits":[]}`,
		`{` + conn + `,"id":"ws_1","page":"pg_2","edits":[{"find":" ","replace":"x"}]}`,
		`{` + conn + `,"id":"ws_1","page":"pg_2","edits":[{"find":"a","replace":"a"}]}`,
		`{` + conn + `,"id":"ws_1","page":"../x","edits":[{"find":"a","replace":"b"}]}`,
		`{` + conn + `,"id":"ws_1","page":"pg_2","base_version":-1,"edits":[{"find":"a","replace":"b"}]}`,
	} {
		e := &orgAccessEngine{}
		if _, err := methods["factory.org_workstream_page_suggest"].call(e, json.RawMessage(bad)); wireCode(t, err) != CodeBadParams || len(e.got) != 0 {
			t.Errorf("%s: %v, sent %+v", bad, err, e.got)
		}
	}
}

// A PAGE'S FORMAT RIDES ON EVERY WRITE THE DESK DECLARES IT ON, and only
// when set: a desk that says none sends the very request it sent before
// (an older server refuses format on a version's save or restore). Raising
// it is one fixed request, and a format that is not one never leaves.
func TestOrgPageFormatRidesOnTheWritesThatDeclareIt(t *testing.T) {
	const conn = `"connection":"c1"`
	const doc = `"doc":"ws/ws_1/page/pg_2"`
	for _, c := range []struct{ method, params, path, body string }{
		{"factory.org_doc_read", `{` + conn + `,` + doc + `}`, "GET /v1/docs/ws/ws_1/page/pg_2", "null"},
		{"factory.org_doc_read", `{` + conn + `,` + doc + `,"since":4,"format":2}`, "GET /v1/docs/ws/ws_1/page/pg_2?format=2&since=4", "null"},
		{"factory.org_doc_send", `{` + conn + `,` + doc + `,"base_seq":4,"update":"AA=="}`, "POST /v1/docs/ws/ws_1/page/pg_2/updates", `{"base_seq":4,"update":"AA=="}`},
		{"factory.org_doc_send", `{` + conn + `,` + doc + `,"base_seq":4,"update":"AA==","format":2}`, "POST /v1/docs/ws/ws_1/page/pg_2/updates", `{"base_seq":4,"update":"AA==","format":2}`},
		{"factory.org_doc_snapshot", `{` + conn + `,` + doc + `,"seq":4,"state":"AA=="}`, "PUT /v1/docs/ws/ws_1/page/pg_2/snapshot", `{"seq":4,"state":"AA=="}`},
		{"factory.org_doc_snapshot", `{` + conn + `,` + doc + `,"seq":4,"state":"AA==","format":2}`, "PUT /v1/docs/ws/ws_1/page/pg_2/snapshot", `{"seq":4,"state":"AA==","format":2}`},
		{"factory.org_workstream_page_snapshot", `{` + conn + `,"id":"ws_1","page":"pg_2","body_md":"Hi","reason":"idle"}`, "POST /v1/workstreams/ws_1/pages/pg_2/versions", `{"body_md":"Hi","reason":"idle"}`},
		{"factory.org_workstream_page_snapshot", `{` + conn + `,"id":"ws_1","page":"pg_2","body_md":"Hi","reason":"idle","format":2}`, "POST /v1/workstreams/ws_1/pages/pg_2/versions", `{"body_md":"Hi","reason":"idle","format":2}`},
		{"factory.org_workstream_page_restore", `{` + conn + `,"id":"ws_1","page":"pg_2","version":3}`, "POST /v1/workstreams/ws_1/pages/pg_2/restore", `{"version":3}`},
		{"factory.org_workstream_page_restore", `{` + conn + `,"id":"ws_1","page":"pg_2","version":3,"format":2}`, "POST /v1/workstreams/ws_1/pages/pg_2/restore", `{"version":3,"format":2}`},
		{"factory.org_workstream_page_format", `{` + conn + `,"workstream_id":"ws_1","page_id":"pg_2","format":2}`, "POST /v1/workstreams/ws_1/pages/pg_2/format", `{"format":2}`},
	} {
		e := &orgAccessEngine{}
		if _, err := methods[c.method].call(e, json.RawMessage(c.params)); err != nil {
			t.Fatalf("%s %s: %v", c.method, c.params, err)
		}
		if len(e.got) != 1 {
			t.Fatalf("%s sent %+v", c.method, e.got)
		}
		body, _ := json.Marshal(e.got[0].Body)
		if got := e.got[0].Method + " " + e.got[0].Path; got != c.path || string(body) != c.body {
			t.Errorf("%s %s built %s %s; want %s %s", c.method, c.params, got, body, c.path, c.body)
		}
	}
	for _, bad := range []struct{ method, params string }{
		{"factory.org_workstream_page_format", `{` + conn + `,"workstream_id":"ws_1","page_id":"pg_2","format":0}`},
		{"factory.org_workstream_page_format", `{` + conn + `,"workstream_id":"ws_1","page_id":"","format":2}`},
		{"factory.org_workstream_page_format", `{` + conn + `,"workstream_id":"../x","page_id":"pg_2","format":2}`},
		{"factory.org_doc_send", `{` + conn + `,` + doc + `,"base_seq":4,"update":"AA==","format":-1}`},
		{"factory.org_doc_read", `{` + conn + `,` + doc + `,"format":-1}`},
		{"factory.org_workstream_page_restore", `{` + conn + `,"id":"ws_1","page":"pg_2","version":3,"format":-2}`},
	} {
		e := &orgAccessEngine{}
		if _, err := methods[bad.method].call(e, json.RawMessage(bad.params)); wireCode(t, err) != CodeBadParams || len(e.got) != 0 {
			t.Errorf("%s %s: %v, sent %+v", bad.method, bad.params, err, e.got)
		}
	}
}
