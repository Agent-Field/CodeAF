package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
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
		{"factory.org_workstream_task_create", `{"connection":"c","ws":"ws_1","title":"Book the venue","done_by":{"kind":"person","id":"abir"},"words_by":"afi","chat":"afi-today","turn":3}`, http.MethodPost, "/v1/workstreams/ws_1/tasks", "", `{"title":"Book the venue","done_by":{"kind":"person","id":"abir"},"words_by":"afi","chat":"afi-today","turn":3}`, "afi_turn_receipts"},
		// A subtask made to wait on nothing says so: an absent waiting_on takes its parent's.
		{"factory.org_workstream_task_create", `{"connection":"c","ws":"ws_1","title":"Cat's review","done_by":{"kind":"person","id":"cat"},"parent":"task_1","waiting_on":[]}`, http.MethodPost, "/v1/workstreams/ws_1/tasks", "", `{"title":"Cat's review","done_by":{"kind":"person","id":"cat"},"waiting_on":[],"parent":"task_1"}`, "workstream_task_subtasks"},
		{"factory.org_workstream_task_create", `{"connection":"c","ws":"ws_1","title":"Bob's review","done_by":{"kind":"person","id":"bob"},"parent":"task_1"}`, http.MethodPost, "/v1/workstreams/ws_1/tasks", "", `{"title":"Bob's review","done_by":{"kind":"person","id":"bob"},"parent":"task_1"}`, "workstream_task_subtasks"},
		{"factory.org_workstream_order_create", `{"connection":"c","ws":"ws_1","title":"Review","when":"every 1h","does":"Review the notes","words_by":"afi","on":false,"chat":"afi-today","turn":3}`, http.MethodPost, "/v1/workstreams/ws_1/orders", "", `{"title":"Review","when":"every 1h","does":"Review the notes","words_by":"afi","on":false,"chat":"afi-today","turn":3}`, "afi_turn_receipts"},
		{"factory.org_workstream_file_create", `{"connection":"c","id":"ws_1","kind":"link","name":"Venue","url":"https://example.com","made_by":{"kind":"afi"},"chat":"afi-today","turn":3}`, http.MethodPost, "/v1/workstreams/ws_1/files", "", `{"kind":"link","name":"Venue","made_by":{"kind":"afi","name":""},"url":"https://example.com","chat":"afi-today","turn":3}`, "afi_turn_receipts"},
		{"afi.turn.effects", `{"connection":"c","ws":"ws_1","chat":"afi-today","turn":"3"}`, http.MethodGet, "/v1/workstreams/ws_1/agent/turns/3/effects?chat=afi-today", "", "null", "afi_turn_receipts"},
		{"afi.permissions.set", `{"connection":"c","ws":"ws_1","action":"task_edits","mode":"never","rev":0}`, http.MethodPut, "/v1/workstreams/ws_1/agent/permissions/task_edits", "0", `{"mode":"never"}`, "afi_task_policy"},
		{"afi.preferences.get", `{"connection":"c","ws":"ws_1"}`, http.MethodGet, "/v1/workstreams/ws_1/agent/preferences", "", "null", "afi_reply_preferences"},
		{"afi.ask_answer.quote", `{"connection":"c","ws":"ws_1","id":"task_1","rev":1,"ask":"ask_1","option":"yes","approved":true}`, http.MethodPost, "/v1/workstreams/ws_1/tasks/task_1/afi-answer-quote", "1", `{"ask":"ask_1","option":"yes","approved":true}`, "afi_ask_answer_quote"},
		{"follows.summary.quote", `{"connection":"c","ws":"ws_1","kind":"document","id":"fl_1","rev":1,"draft_revision":0,"draft_text":"In progress","model":"fixture/text"}`, http.MethodPost, "/v1/workstreams/ws_1/follows/document/fl_1/summary/quote", "1", `{"draft_revision":0,"draft_text":"In progress","model":"fixture/text"}`, "follow_summary_draft"},
		{"afi.planning.quote", `{"connection":"c","id":"ws_1","rev":1,"seq":2,"text":"Plan a rollout"}`, http.MethodPost, "/v1/workstreams/ws_1/agent/planning-quote", "1", `{"text":"Plan a rollout","seq":2}`, "afi_planning_quote"},
		{"factory.org_workstream_agent_send", `{"connection":"c","id":"ws_1","text":"Plan a rollout","planning_quote_id":"q_1","planning_approved":true}`, http.MethodPost, "/v1/workstreams/ws_1/agent/messages", "", `{"planning_approved":true,"planning_quote_id":"q_1","text":"Plan a rollout"}`, "afi_planning_quote"},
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

func TestJobRetryAndProofSendBackKeepTheirRequestsAndRefusals(t *testing.T) {
	for _, tc := range []struct {
		method, path, fields string
	}{
		{"factory.job_retry", "/v1/jobs/7/retry", `"model":"test/model","cap_usd":0.1,"quote_id":"q1"`},
		{"factory.job_retry_estimate", "/v1/jobs/7/retry/estimate", `"model":"test/model","cap_usd":0.1`},
		{"factory.proof_send_back", "/v1/jobs/7/proof/send-back", `"model":"test/model","cap_usd":0.1,"quote_id":"q1","words":"Fix the proof"`},
		{"factory.proof_send_back_estimate", "/v1/jobs/7/proof/send-back/estimate", `"model":"test/model","cap_usd":0.1,"words":"Fix the proof"`},
	} {
		t.Run(tc.method, func(t *testing.T) {
			e := &orgTaskActionEngine{}
			for _, invalid := range []string{`"job":0,"rev":3`, `"job":-7,"rev":3`, `"job":7`, `"job":7,"rev":0`, `"job":7,"rev":-3`} {
				params := json.RawMessage(`{"connection":"c",` + invalid + `,` + tc.fields + `}`)
				_, err := Call(e, tc.method, params)
				if codeOf(err) != CodeBadParams || err.Error() != "bad_params: job and rev are required" || e.request.Method != "" {
					t.Fatalf("params %s returned %v and sent %+v", params, err, e.request)
				}
			}
			params := json.RawMessage(`{"connection":"c","job":7,"rev":3,` + tc.fields + `}`)
			if _, err := Call(e, tc.method, params); err != nil {
				t.Fatal(err)
			}
			req := e.request
			wantBody := `{"rev":3,` + tc.fields + `}`
			if body, err := json.Marshal(req.Body); err != nil || string(body) != wantBody || req.Method != http.MethodPost || req.Path != tc.path || req.IfMatch != "" {
				t.Fatalf("request %+v with body %s, %v, want POST %s with body %s", req, body, err, tc.path, wantBody)
			}
		})
	}
}

func TestTaskAssignmentKeepsTheCrewCapabilityOutOfThePatch(t *testing.T) {
	e := &orgTaskActionEngine{}
	_, err := Call(e, "factory.org_workstream_task_update", json.RawMessage(`{
		"connection":"c","ws":"ws_1","id":"task_1","rev":3,"task_crew_doer":true,
		"owner":{"kind":"person","id":"bob"},"done_by":{"kind":"person","id":"bob"}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	got := e.request
	body, err := json.Marshal(got.Body)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"done_by":{"kind":"person","id":"bob"},"owner":{"kind":"person","id":"bob"}}`
	if got.Method != http.MethodPatch || got.IfMatch != "3" || !got.TaskCrewDoer || string(body) != want {
		t.Fatalf("expected the revision and capability outside the assignment patch, got %+v body %s", got, body)
	}
}

// THE DESK GATES A TASK'S REVIEW AND A STEWARD'S CONTROLS ON THESE WORDS
// (review of PR 3170): an engine that forwards the organization's tasks says
// org_task_review and org_task_stewards, as the server's own list does.
func TestHelloSaysTaskReviewAndStewards(t *testing.T) {
	got := withFactoryOrgFeature(Hello{}, &orgTaskActionEngine{})
	for _, want := range []string{FeatureOrgTaskReview, FeatureOrgTaskStewards} {
		if !slices.Contains(got.Features, want) {
			t.Fatalf("hello lacks %s: %v", want, got.Features)
		}
	}
}
