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
