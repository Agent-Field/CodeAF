package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

type orgTaskActionEngine struct {
	factoryEngine
	request OrgRequest
}

func (e *orgTaskActionEngine) FactoryOrgCall(_ context.Context, _ string, req OrgRequest, out any) error {
	e.request = req
	return json.Unmarshal([]byte(`{"id":"task_1","following":true,"spend_usd":0.25}`), out)
}

func TestProjectAndTaskActionsForwardOnlyTheirDeclaredRequests(t *testing.T) {
	tests := []struct {
		method, params, verb, path, match, body, feature string
	}{
		{"workstream.tasks.transfer", `{"connection":"c","ws":"ws_1","id":"task_1","rev":0,"owner_id":"abir"}`, http.MethodPost, "/v1/workstreams/ws_1/tasks/task_1/transfer", "0", `{"owner_id":"abir"}`, "workstream_task_transfer"},
		{"workstream.tasks.transition", `{"connection":"c","ws":"ws_1","id":"task_1","rev":1,"state":"wont_do","reason":"obsolete"}`, http.MethodPost, "/v1/workstreams/ws_1/tasks/task_1/transition", "1", `{"state":"wont_do","reason":"obsolete"}`, "workstream_task_wont_do"},
		{"workstream.tasks.follow", `{"connection":"c","ws":"ws_1","id":"task_1","on":false}`, http.MethodPut, "/v1/workstreams/ws_1/tasks/task_1/follow", "", `{"on":false}`, "workstream_task_follow"},
		{"workstream.tasks.retry_estimate", `{"connection":"c","ws":"ws_1","id":"task_1","rev":3,"model":"test/model","cap_usd":0.1,"scope":"project"}`, http.MethodPost, "/v1/workstreams/ws_1/tasks/task_1/retry/estimate", "3", `{"model":"test/model","cap_usd":0.1,"scope":"project"}`, "workstream_task_retry"},
		{"workstream.tasks.retry", `{"connection":"c","ws":"ws_1","id":"task_1","rev":3,"model":"test/model","cap_usd":0.1,"file_ids":["file_1"],"scope":"project","quote_id":"quote_1"}`, http.MethodPost, "/v1/workstreams/ws_1/tasks/task_1/retry", "3", `{"model":"test/model","cap_usd":0.1,"file_ids":["file_1"],"scope":"project","quote_id":"quote_1"}`, "workstream_task_retry"},
		{"factory.job_retry_estimate", `{"connection":"c","job":7,"rev":3,"model":"test/model","cap_usd":0.1}`, http.MethodPost, "/v1/jobs/7/retry/estimate", "", `{"rev":3,"model":"test/model","cap_usd":0.1}`, "factory_job_retry"},
		{"factory.job_retry", `{"connection":"c","job":7,"rev":3,"model":"test/model","cap_usd":0.1,"quote_id":"quote_1"}`, http.MethodPost, "/v1/jobs/7/retry", "", `{"rev":3,"model":"test/model","cap_usd":0.1,"quote_id":"quote_1"}`, "factory_job_retry"},
		{"workstream.tasks.retry_on_files", `{"connection":"c","ws":"ws_1","id":"task_1","rev":3,"action":"arm","model":"test/model","cap_usd":0.1,"scope":"project","file_requirements":["Notes"],"quote_id":"quote_1"}`, http.MethodPost, "/v1/workstreams/ws_1/tasks/task_1/retry_on_files", "3", `{"action":"arm","file_requirements":["Notes"],"model":"test/model","cap_usd":0.1,"scope":"project","quote_id":"quote_1"}`, "workstream_task_retry_on_files"},
		{"project.templates.list", `{"connection":"c","space":"ws_1"}`, http.MethodGet, "/v1/workstreams/ws_1/templates", "", "null", "project_templates"},
		{"project.templates.save", `{"connection":"c","space":"ws_1","id":"weekly","rev":0,"name":"Weekly","headings":["Ready"],"orders":[]}`, http.MethodPut, "/v1/workstreams/ws_1/templates/weekly", "0", `{"name":"Weekly","headings":["Ready"],"orders":[]}`, "project_templates"},
		{"project.templates.apply", `{"connection":"c","space":"ws_1","id":"weekly","rev":1,"name":"New project","owner":{"kind":"person","id":"abir"},"preview":true}`, http.MethodPost, "/v1/workstreams/ws_1/templates/weekly/apply", "1", `{"name":"New project","owner":{"kind":"person","id":"abir"},"preview":true}`, "project_templates"},
		{"project.move", `{"connection":"c","id":"ws_1","rev":1,"parent":"ws_2"}`, http.MethodPatch, "/v1/workstreams/ws_1", "1", `{"parent":"ws_2"}`, "project_move"},
		{"afi.turn.effects", `{"connection":"c","ws":"ws_1","chat":"chat_x","turn":"turn_1"}`, http.MethodGet, "/v1/workstreams/ws_1/agent/turns/turn_1/effects?chat=chat_x", "", "null", "afi_turn_effects"},
		{"afi.turn.undo", `{"connection":"c","ws":"ws_1","turn":"turn_1","objects":[{"id":"task_1","rev":1}]}`, http.MethodPost, "/v1/workstreams/ws_1/agent/turns/turn_1/undo", "", `{"objects":[{"id":"task_1","rev":1}]}`, "afi_turn_effects"},
		{"afi.permissions.set", `{"connection":"c","ws":"ws_1","action":"task_edits","mode":"never","rev":0}`, http.MethodPut, "/v1/workstreams/ws_1/agent/permissions/task_edits", "0", `{"mode":"never"}`, "afi_task_policy"},
		{"afi.preferences.get", `{"connection":"c","ws":"ws_1"}`, http.MethodGet, "/v1/workstreams/ws_1/agent/preferences", "", "null", "afi_reply_preferences"},
		{"follows.set", `{"connection":"c","ws":"ws_1","id":"task_1","kind":"task","on":false,"rev":1}`, http.MethodPut, "/v1/workstreams/ws_1/follows/task/task_1", "1", `{"on":false}`, "task_follows"},
		{"work.next_attention", `{"connection":"c","ws":"ws_1"}`, http.MethodGet, "/v1/workstreams/ws_1/next-attention", "", "null", "work_next_attention"},
		{"factory.jobs.next_gate", `{"connection":"c","ws":"ws_1","job":1}`, http.MethodGet, "/v1/workstreams/ws_1/jobs/1/next-gate", "", "null", "work_next_attention"},
	}
	for _, tc := range tests {
		t.Run(tc.method, func(t *testing.T) {
			e := &orgTaskActionEngine{}
			bind, ok := methods[tc.method]
			if !ok {
				t.Fatal("method is missing")
			}
			if _, err := bind.call(e, json.RawMessage(tc.params)); err != nil {
				t.Fatal(err)
			}
			got := e.request
			body, err := json.Marshal(got.Body)
			if err != nil {
				t.Fatal(err)
			}
			if got.Method != tc.verb || got.Path != tc.path || got.IfMatch != tc.match || string(body) != tc.body {
				t.Fatalf("request %+v body %s", got, body)
			}
			hello := withFactoryOrgTasksFeature(Hello{}, e)
			wire, err := json.Marshal(hello)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Features []string `json:"features"`
			}
			if err := json.Unmarshal(wire, &decoded); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, feature := range decoded.Features {
				found = found || feature == tc.feature
			}
			if !found {
				t.Fatalf("feature %s missing in %s", tc.feature, wire)
			}
		})
	}
}
