package appwire

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestOrgChatTransitionsForwardToTheirFixedRoutes(t *testing.T) {
	const chat = "ch_01M4NDBP10N35T1E290XX087HF"
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"project", "project", api.AgentChatProject{Name: "Release"}},
		{"always_on", "always-on", api.OrgAgentNew{Name: "Release", Instructions: "Plan the release"}},
		{"crew", "crew", api.AgentChatCrew{Name: "Release", Instructions: "Plan the release", Helper: "Review rollout metrics"}},
	} {
		t.Run(c.method, func(t *testing.T) {
			e := &orgAccessEngine{}
			method := methods["factory.org_workstream_chat_"+c.method]
			params := json.RawMessage(`{"connection":"c1","id":"ws_1","chat":"` + chat + `","name":"Release","instructions":"Plan the release","helper":"Review rollout metrics"}`)
			if _, err := method.call(e, params); err != nil {
				t.Fatal(err)
			}
			want := OrgRequest{Method: http.MethodPost, Path: "/v1/workstreams/ws_1/chats/" + chat + "/" + c.path, Body: c.body}
			if len(e.got) != 1 || !reflect.DeepEqual(e.got[0], want) {
				t.Fatalf("forwarded %+v, want %+v", e.got, want)
			}
		})
	}
}
