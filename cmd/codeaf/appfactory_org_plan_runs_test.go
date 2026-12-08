package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// STOP A PLAN, ITS RUNS, AND START WHAT'S READY reach the server as one
// request each on their own routes, and the hello says the server has them.
func TestOrgPlanStopRunsAndStartReadyForwardToTheServer(t *testing.T) {
	o, wire, id := attachOrg(t)
	if !strings.Contains(wire.hello, `"org_task_plan_runs"`) {
		t.Fatalf("hello lacks org_task_plan_runs: %s", wire.hello)
	}
	o.answer = func(method, uri string) (int, any) {
		switch {
		case strings.HasSuffix(uri, "/stop_plan"):
			return 200, map[string]any{"group": "grp_x", "stopped_by": map[string]any{"id": "santosh", "name": "Santosh"}, "at": "2026-12-07T10:00:00.000000000Z"}
		case strings.Contains(uri, "/runs"):
			return 200, map[string]any{}
		case strings.HasSuffix(uri, "/start_ready"):
			return 200, map[string]any{"dry_run": true}
		}
		return 0, nil
	}
	c := func(extra map[string]any) map[string]any {
		out := map[string]any{"connection": id}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	last := func() (string, string) {
		o.mu.Lock()
		defer o.mu.Unlock()
		sent := ""
		if o.lastBody != nil {
			raw, _ := json.Marshal(o.lastBody)
			sent = string(raw)
		}
		return o.asks[len(o.asks)-1], sent
	}
	for _, tc := range []struct {
		method string
		params map[string]any
		ask    string
		body   string
	}{
		{"factory.org_workstream_plan_stop", map[string]any{"ws": "ws_1", "group": "grp_x"}, "POST /v1/workstreams/ws_1/tasks/stop_plan", `{"group":"grp_x"}`},
		{"factory.org_workstream_task_runs", map[string]any{"ws": "ws_1", "id": "tk_1"}, "GET /v1/workstreams/ws_1/tasks/tk_1/runs", ``},
		{"factory.org_workstream_plan_runs", map[string]any{"ws": "ws_1", "group": "grp_x"}, "GET /v1/workstreams/ws_1/tasks/runs?group=grp_x", ``},
		{"factory.org_tasks_start_ready", map[string]any{"scope": "mine", "dry_run": true}, "POST /v1/tasks/start_ready", `{"dry_run":true,"scope":"mine"}`},
		{"factory.org_tasks_start_ready", map[string]any{"scope": "mine", "workstreams": []string{"ws_1"}}, "POST /v1/tasks/start_ready", `{"scope":"mine","workstreams":["ws_1"]}`},
	} {
		o.since()
		var out json.RawMessage
		wire.must(tc.method, c(tc.params), &out)
		if ask, body := last(); ask != tc.ask || body != tc.body {
			t.Fatalf("%s sent %q body %s; want %q %s", tc.method, ask, body, tc.ask, tc.body)
		}
	}

	// The answers' lists are lists, never null.
	var stop appwire.OrgPlanStop
	wire.must("factory.org_workstream_plan_stop", c(map[string]any{"ws": "ws_1", "group": "grp_x"}), &stop)
	if stop.Stopped == nil || stop.Held == nil {
		t.Fatalf("a plan stop's lists came back null: %+v", stop)
	}
	var runs appwire.OrgTaskRuns
	wire.must("factory.org_workstream_task_runs", c(map[string]any{"ws": "ws_1", "id": "tk_1"}), &runs)
	if runs.Runs == nil {
		t.Fatal("no runs came back null")
	}
	var ready appwire.OrgStartReady
	wire.must("factory.org_tasks_start_ready", c(map[string]any{"scope": "mine"}), &ready)
	if ready.Started == nil || ready.LeftOut == nil {
		t.Fatalf("start what's ready's lists came back null: %+v", ready)
	}

	// Refused before anything is sent.
	o.since()
	for _, bad := range []struct {
		method string
		params map[string]any
	}{
		{"factory.org_workstream_plan_stop", map[string]any{"ws": "ws_1", "group": ""}},
		{"factory.org_workstream_plan_runs", map[string]any{"ws": "ws_1", "group": " "}},
		{"factory.org_workstream_task_runs", map[string]any{"ws": "ws_1", "id": "../x"}},
		{"factory.org_tasks_start_ready", map[string]any{"scope": "everyone"}},
	} {
		wire.mustFail(bad.method, c(bad.params), appwire.CodeBadParams)
	}
	o.mu.Lock()
	sent := len(o.asks)
	o.mu.Unlock()
	if sent != 0 {
		t.Fatalf("a refused call reached the server %d times", sent)
	}
}
