package appwire

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// orgAccessEngine is a factory engine that also carries organization requests,
// and keeps each one it is handed.
type orgAccessEngine struct {
	factoryEngine
	got []OrgRequest
}

func (e *orgAccessEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, _ any) error {
	e.got = append(e.got, req)
	return nil
}

// THE APP NEVER CHOOSES A PATH: every access method is one request whose path
// is built here from a checked id and whose body is the fields the route takes.
func TestOrgAccessMethodsBuildOneFixedRequestEach(t *testing.T) {
	const conn = `"connection":"c1"`
	grant := `"kind":"workstream","id":"ws_1","subject":{"kind":"person","id":"mia"},"role":"edit","expires_at":"2027-01-02T03:04:05Z","note":" for the launch "`
	cases := []struct {
		method, params string
		want           OrgRequest
	}{
		{"factory.org_policy", `{` + conn + `}`, OrgRequest{Method: http.MethodGet, Path: "/v1/org/policy"}},
		{"factory.org_conversation_share_list", `{` + conn + `,"limit":10,"cursor":"a&limit=99"}`,
			OrgRequest{Method: http.MethodGet, Path: "/v1/conversation-shares?cursor=a%26limit%3D99&limit=10"}},
		{"factory.org_workstream_chat_delete", `{` + conn + `,"id":"ws_1","chat":"ch_01M4NDBP10N35T1E290XX087HF","confirm":true}`,
			OrgRequest{Method: http.MethodPost, Path: "/v1/workstreams/ws_1/chats/ch_01M4NDBP10N35T1E290XX087HF/delete", Body: map[string]bool{"confirm": true}}},
		{"factory.org_workstream_chat_always_off", `{` + conn + `,"id":"ws_1","chat":"ch_01M4NDBP10N35T1E290XX087HF","rev":3}`,
			OrgRequest{Method: http.MethodPost, Path: "/v1/workstreams/ws_1/chats/ch_01M4NDBP10N35T1E290XX087HF/always-off", IfMatch: "3"}},
		{"factory.org_policy_set", `{` + conn + `,"policy":{"rev":3,"roles":[]}}`,
			OrgRequest{Method: http.MethodPut, Path: "/v1/org/policy", Body: json.RawMessage(`{"rev":3,"roles":[]}`)}},
		{"factory.org_resource", `{` + conn + `,"kind":"workstream","id":"ws_1"}`, OrgRequest{Method: http.MethodGet, Path: "/v1/resources/workstream/ws_1"}},
		{"factory.org_grants", `{` + conn + `,"kind":"chat","id":"ch_x"}`, OrgRequest{Method: http.MethodGet, Path: "/v1/resources/chat/ch_x/grants"}},
		{"factory.org_grant_add", `{` + conn + `,` + grant + `}`, OrgRequest{Method: http.MethodPost, Path: "/v1/resources/workstream/ws_1/grants",
			Body: map[string]any{"subject": OrgGrantSubject{Kind: "person", ID: "mia"}, "role": "edit", "expires_at": "2027-01-02T03:04:05Z", "note": "for the launch"}}},
		{"factory.org_grant_preview", `{` + conn + `,` + grant + `}`, OrgRequest{Method: http.MethodPost, Path: "/v1/resources/workstream/ws_1/grants/preview",
			Body: map[string]any{"subject": OrgGrantSubject{Kind: "person", ID: "mia"}, "role": "edit", "expires_at": "2027-01-02T03:04:05Z", "note": "for the launch"}}},
		{"factory.org_grant_remove", `{` + conn + `,"kind":"canvas","id":"cv_1","grant":"g_7"}`, OrgRequest{Method: http.MethodDelete, Path: "/v1/resources/canvas/cv_1/grants/g_7"}},
		{"factory.org_move", `{` + conn + `,"kind":"canvas","id":"cv_1","to":"ws_2"}`, OrgRequest{Method: http.MethodPost, Path: "/v1/resources/canvas/cv_1/move",
			Body: map[string]string{"to": "ws_2"}}},
		{"factory.org_access_batch", `{` + conn + `,"kind":"workstream","id":"ws_1","expect":[{"subject":{"kind":"person","id":"mia"},"grants":["g_7"],"share":""}],` +
			`"add":[{"subject":{"kind":"person","id":"mia"},"role":"comment","expires_at":"2027-01-02T03:04:05Z"}],"remove":["g_7"],"shares":[{"kind":"person","id":"mia","role":"edit"}]}`,
			OrgRequest{Method: http.MethodPost, Path: "/v1/resources/workstream/ws_1/grants/batch", Body: map[string]any{
				"expect": []api.GrantExpect{{Subject: api.AccessSubject{Kind: "person", ID: "mia"}, Grants: []string{"g_7"}, Share: new(string)}},
				"add":    []map[string]any{{"subject": OrgGrantSubject{Kind: "person", ID: "mia"}, "role": "comment", "expires_at": "2027-01-02T03:04:05Z"}},
				"remove": []string{"g_7"},
				"shares": []api.ShareSet{{Kind: "person", ID: "mia", Role: "edit"}},
			}}},
		{"factory.org_access_batch", `{` + conn + `,"kind":"chat","id":"ch_x"}`, OrgRequest{Method: http.MethodPost, Path: "/v1/resources/chat/ch_x/grants/batch", Body: map[string]any{}}},
		// An exact expectation (org_access_exact) and a share expected on a canvas ride on as the desk sent them.
		{"factory.org_access_batch", `{` + conn + `,"kind":"canvas","id":"cv_1","expect":[{"subject":{"kind":"person","id":"mia"},"grants":["g_7","g_8"],"exact":true},` +
			`{"subject":{"kind":"person","id":"abir"},"exact":true,"share":"edit"}],"remove":["g_9"]}`,
			OrgRequest{Method: http.MethodPost, Path: "/v1/resources/canvas/cv_1/grants/batch", Body: map[string]any{
				"expect": []api.GrantExpect{{Subject: api.AccessSubject{Kind: "person", ID: "mia"}, Grants: []string{"g_7", "g_8"}, Exact: true},
					{Subject: api.AccessSubject{Kind: "person", ID: "abir"}, Exact: true, Share: func() *string { s := "edit"; return &s }()}},
				"remove": []string{"g_9"},
			}}},
	}
	for _, c := range cases {
		e := &orgAccessEngine{}
		if _, err := methods[c.method].call(e, json.RawMessage(c.params)); err != nil {
			t.Fatalf("%s: %v", c.method, err)
		}
		if len(e.got) != 1 || !reflect.DeepEqual(e.got[0], c.want) {
			t.Errorf("%s built %+v, want %+v", c.method, e.got, c.want)
		}
	}
}

// An id that could climb out of its segment, or a body that is not a policy, never reaches the server.
func TestOrgAccessMethodsRefuseWhatCouldChooseAPath(t *testing.T) {
	const conn = `"connection":"c1"`
	for _, c := range []struct{ method, params string }{
		{"factory.org_grants", `{` + conn + `,"kind":"chat/../x","id":"ch_x"}`},
		{"factory.org_grants", `{` + conn + `,"kind":"Chat","id":"ch_x"}`},
		{"factory.org_grants", `{` + conn + `,"kind":"chat","id":"../org/policy"}`},
		{"factory.org_grants", `{` + conn + `,"kind":"chat","id":"a?b"}`},
		{"factory.org_grant_remove", `{` + conn + `,"kind":"chat","id":"ch_x","grant":"g/1"}`},
		{"factory.org_grant_remove", `{` + conn + `,"kind":"chat","id":"ch_x","grant":""}`},
		{"factory.org_grant_add", `{` + conn + `,"kind":"chat","id":"ch_x","subject":{"kind":"person","id":""},"role":"view"}`},
		{"factory.org_grant_add", `{` + conn + `,"kind":"chat","id":"ch_x","subject":{"kind":"a/b","id":"mia"},"role":"view"}`},
		{"factory.org_grant_add", `{` + conn + `,"kind":"chat","id":"ch_x","subject":{"kind":"person","id":"mia"},"role":""}`},
		{"factory.org_move", `{` + conn + `,"kind":"canvas","id":"cv_1","to":""}`},
		{"factory.org_move", `{` + conn + `,"kind":"canvas","id":"cv_1","to":"ws/2"}`},
		{"factory.org_policy_set", `{` + conn + `,"policy":[1]}`},
		{"factory.org_policy_set", `{` + conn + `,"policy":"x"}`},
		{"factory.org_policy_set", `{` + conn + `}`},
		{"factory.org_policy", `{}`},
		{"factory.org_workstream_chat_delete", `{` + conn + `,"id":"ws_1","chat":"ch_01M4NDBP10N35T1E290XX087HF"}`},
		{"factory.org_workstream_chat_delete", `{` + conn + `,"id":"ws_1","chat":"../other","confirm":true}`},
		{"factory.org_workstream_chat_always_off", `{` + conn + `,"id":"ws_1","chat":"ch_01M4NDBP10N35T1E290XX087HF"}`},
		{"factory.org_conversation_share_list", `{` + conn + `,"limit":101}`},
		{"factory.org_access_batch", `{` + conn + `,"kind":"chat","id":"ch_x","remove":["g/1"]}`},
		{"factory.org_access_batch", `{` + conn + `,"kind":"chat","id":"ch_x","expect":[{"subject":{"kind":"person","id":"mia"},"grants":["../x"]}]}`},
		{"factory.org_access_batch", `{` + conn + `,"kind":"chat","id":"ch_x","add":[{"subject":{"kind":"person","id":"mia"},"role":""}]}`},
		{"factory.org_access_batch", `{` + conn + `,"kind":"workstream","id":"ws_1","shares":[{"kind":"org","id":"*","role":"view"}]}`},
	} {
		e := &orgAccessEngine{}
		_, err := methods[c.method].call(e, json.RawMessage(c.params))
		if wireCode(t, err) != CodeBadParams || len(e.got) != 0 {
			t.Errorf("%s %s: err %v, requests %+v", c.method, c.params, err, e.got)
		}
	}
}

// The hello word is announced only by an engine that can carry organization requests.
func TestOrgAccessIsAnnouncedOnlyByAnEngineThatServesIt(t *testing.T) {
	for _, e := range []Engine{&fakeEngine{}, &factoryEngine{}} {
		if h := withFactoryOrgAccessFeature(Hello{}, e); slices.Contains(h.Features, FeatureOrgAccess) {
			t.Errorf("%T announced %v", e, h.Features)
		}
		if _, err := methods["factory.org_policy"].call(e, json.RawMessage(`{"connection":"c1"}`)); wireCode(t, err) != CodeUnknownMethod {
			t.Errorf("%T: %v", e, err)
		}
	}
	if h := withFactoryOrgAccessFeature(Hello{}, &orgAccessEngine{}); !slices.Contains(h.Features, FeatureOrgAccess) {
		t.Fatalf("announced %v", h.Features)
	}
}

func TestContractM1OrgTranscriptForwardsOneCheckedGet(t *testing.T) {
	const method = "factory.org_transcript"
	const conn = `"connection":"c1"`
	for _, want := range []struct{ params, path string }{
		{`"kind":"chat","id":"ch_1"`, "/v1/resources/chat/ch_1/transcript"},
		{`"kind":"session","id":"afi:ws_1:mia","since":3`, "/v1/resources/session/afi:ws_1:mia/transcript?since=3"},
	} {
		e := &orgAccessEngine{}
		if _, err := methods[method].call(e, json.RawMessage(`{`+conn+`,`+want.params+`}`)); err != nil {
			t.Fatal(err)
		}
		if len(e.got) != 1 || !reflect.DeepEqual(e.got[0], OrgRequest{Method: http.MethodGet, Path: want.path}) {
			t.Fatalf("requests: %+v", e.got)
		}
	}
	for _, bad := range []string{
		`"kind":"chat/../policy","id":"ch_1"`,
		`"kind":"chat","id":"../policy"`,
		`"kind":"chat","id":"ch_1?since=9"`,
		`"kind":"chat","id":"ch_1","since":-1`,
	} {
		e := &orgAccessEngine{}
		_, err := methods[method].call(e, json.RawMessage(`{`+conn+`,`+bad+`}`))
		if wireCode(t, err) != CodeBadParams || len(e.got) != 0 {
			t.Fatalf("%s: %v, requests %+v", bad, err, e.got)
		}
	}
}

func TestContractM2ProtocolNamesMovesTranscriptsAndLapses(t *testing.T) {
	methods, _ := documented(t)
	if !methods["factory.org_transcript"] {
		t.Fatal("the protocol method table lacks factory.org_transcript")
	}
	raw, err := os.ReadFile(protocolDoc)
	if err != nil {
		t.Fatal(err)
	}
	for _, words := range []string{
		"Only the chat's owner can move it",
		"`agent_usable`",
		"`agent_words`",
		"GET /v1/resources/{kind}/{id}/transcript",
		"A chat move or a lapse of a grant on a registered resource",
		"resource.changed {kind, id}",
	} {
		if !strings.Contains(string(raw), words) {
			t.Errorf("missing protocol words %q", words)
		}
	}
}

// grantIDs is n grant ids, as the server gives them.
func grantIDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "g_" + strings.Repeat("0", 20) + strconv.Itoa(100000+i)
	}
	return out
}

// THE SHARES ROUTES CARRY EXPECT, AND A BATCH'S ROW LISTS ARE AS LONG AS AN
// ITEM'S ROWS (review round 6, D3 and D5): expect rides on
// factory.org_workstream_shares and factory.org_canvas_shares exactly as the
// desk sent it, and only when it sent it; a batch takes up to 5000 grant ids
// in remove and in each expectation's grants, and still 100 adds, shares and
// expectations.
func TestOrgSharesCarryExpectAndBatchRowListsAreLong(t *testing.T) {
	const conn = `"connection":"c1"`
	expect := `"expect":[{"subject":{"kind":"person","id":" abir "},"grants":["g_7"],"exact":true}]`
	for _, c := range []struct{ method, params, body string }{
		{"factory.org_workstream_shares", `{` + conn + `,"id":"ws_1","shares":[],"owner":{"kind":"person","id":"mia"},"rev":4,` + expect + `}`,
			`{"shares":[],"owner":{"kind":"person","id":"mia"},"rev":4,"include_linked":false,"expect":[{"subject":{"kind":"person","id":"abir"},"grants":["g_7"],"exact":true}]}`},
		{"factory.org_workstream_shares", `{` + conn + `,"id":"ws_1","shares":[],"rev":4}`, `{"shares":[],"rev":4,"include_linked":false}`},
		{"factory.org_canvas_shares", `{` + conn + `,"id":"cv_launch000001","shares":[],"owner":{"kind":"person","id":"mia"},` + expect + `}`,
			`{"shares":[],"owner":{"kind":"person","id":"mia"},"expect":[{"subject":{"kind":"person","id":"abir"},"grants":["g_7"],"exact":true}]}`},
		{"factory.org_canvas_shares", `{` + conn + `,"id":"cv_launch000001","shares":[]}`, `{"shares":[]}`},
	} {
		e := &orgAccessEngine{}
		if _, err := methods[c.method].call(e, json.RawMessage(c.params)); err != nil {
			t.Fatalf("%s %s: %v", c.method, c.params, err)
		}
		if len(e.got) != 1 {
			t.Fatalf("%s sent %d requests", c.method, len(e.got))
		}
		if body, _ := json.Marshal(e.got[0].Body); string(body) != c.body {
			t.Errorf("%s sent %s, want %s", c.method, body, c.body)
		}
	}

	ids := func(n int) string { raw, _ := json.Marshal(grantIDs(n)); return string(raw) }
	subjects := func(n int) string {
		out := make([]string, n)
		for i := range out {
			out[i] = `{"subject":{"kind":"person","id":"abir"}}`
		}
		return "[" + strings.Join(out, ",") + "]"
	}
	repeat := func(n int, one string) string { return "[" + strings.TrimSuffix(strings.Repeat(one+",", n), ",") + "]" }
	batch := func(fields string) string { return `{` + conn + `,"kind":"workstream","id":"ws_1",` + fields + `}` }
	// 101 removals held to exactly those 101 go on whole.
	e := &orgAccessEngine{}
	if _, err := methods["factory.org_access_batch"].call(e, json.RawMessage(batch(`"remove":`+ids(101)+`,"expect":[{"subject":{"kind":"person","id":"abir"},"grants":`+ids(101)+`,"exact":true}]`))); err != nil {
		t.Fatalf("101 removals: %v", err)
	}
	if body := e.got[0].Body.(map[string]any); len(body["remove"].([]string)) != 101 || len(body["expect"].([]api.GrantExpect)[0].Grants) != 101 {
		t.Fatalf("101 removals were sent as %+v", body)
	}
	if _, err := methods["factory.org_access_batch"].call(&orgAccessEngine{}, json.RawMessage(batch(`"remove":`+ids(5000)))); err != nil {
		t.Fatalf("5000 removals: %v", err)
	}
	for _, c := range []struct{ method, params, words string }{
		{"factory.org_access_batch", batch(`"remove":` + ids(5001)), "at most 5000"},
		{"factory.org_access_batch", batch(`"expect":[{"subject":{"kind":"person","id":"abir"},"grants":` + ids(5001) + `}]`), "at most 5000"},
		{"factory.org_access_batch", batch(`"expect":` + subjects(101)), "at most 100"},
		{"factory.org_access_batch", batch(`"add":` + repeat(101, `{"subject":{"kind":"person","id":"mia"},"role":"view"}`)), "at most 100"},
		{"factory.org_access_batch", batch(`"shares":` + repeat(101, `{"kind":"person","id":"mia","role":"view"}`)), "at most 100"},
		{"factory.org_workstream_shares", `{` + conn + `,"id":"ws_1","expect":[{"subject":{"kind":"person","id":"abir"},"grants":["g/1"]}]}`, "expect.grants"},
		{"factory.org_workstream_shares", `{` + conn + `,"id":"ws_1","expect":[{"subject":{"kind":"a/b","id":"abir"},"grants":["g_1"]}]}`, "expect.subject"},
		{"factory.org_workstream_shares", `{` + conn + `,"id":"ws_1","expect":` + subjects(101) + `}`, "at most 100"},
		{"factory.org_workstream_shares", `{` + conn + `,"id":"ws_1","expect":[{"subject":{"kind":"person","id":"abir"},"grants":` + ids(5001) + `}]}`, "at most 5000"},
		{"factory.org_canvas_shares", `{` + conn + `,"id":"cv_launch000001","shares":[],"expect":[{"subject":{"kind":"person","id":"abir"},"grants":["../x"]}]}`, "expect.grants"},
		{"factory.org_canvas_shares", `{` + conn + `,"id":"cv_launch000001","shares":[],"expect":[{"subject":{"kind":"person","id":""}}]}`, "expect.subject"},
		{"factory.org_canvas_shares", `{` + conn + `,"id":"cv_launch000001","shares":[],"expect":` + subjects(101) + `}`, "at most 100"},
	} {
		e := &orgAccessEngine{}
		_, err := methods[c.method].call(e, json.RawMessage(c.params))
		var wire *Error
		if wireCode(t, err) != CodeBadParams || len(e.got) != 0 || !errors.As(err, &wire) || !strings.Contains(wire.Message, c.words) {
			t.Errorf("%s: err %v, requests %d; want bad_params naming %q", c.method, err, len(e.got), c.words)
		}
	}
	hello := withFactoryOrgAccessFeature(Hello{}, &orgAccessEngine{})
	for _, word := range []string{FeatureOrgSharesExpect, FeatureOrgAccessBatchLarge} {
		if !slices.Contains(hello.Features, word) {
			t.Errorf("hello lacks %s: %v", word, hello.Features)
		}
	}
}
