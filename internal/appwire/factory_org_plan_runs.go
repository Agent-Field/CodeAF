package appwire

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── STOP A PLAN, A TASK'S RUNS, START WHAT'S READY (E2, E3, E8) ───────────
//
//	factory.org_workstream_plan_stop OrgPlanParams        -> OrgPlanStop     POST /v1/workstreams/{id}/tasks/stop_plan
//	factory.org_workstream_task_runs OrgTaskParams        -> OrgTaskRuns     GET  /v1/workstreams/{id}/tasks/{tid}/runs
//	factory.org_workstream_plan_runs OrgPlanParams        -> OrgTaskRuns     GET  /v1/workstreams/{id}/tasks/runs?group=
//	factory.org_tasks_start_ready    OrgStartReadyParams  -> OrgStartReady   POST /v1/tasks/start_ready
//
// The shapes are the server's (internal/factory/api/workstream_plan_runs.go);
// the desk sends a Personal workstream's equivalents through its own
// commands. Every list in an answer is a list, never null.

// FeatureOrgTaskPlanRuns is the hello word for the methods above.
const FeatureOrgTaskPlanRuns = api.FeatureTaskPlanRuns

// OrgPlanParams names a workstream's plan by its group id.
type OrgPlanParams struct {
	OrgConn
	WS    string `json:"ws"`
	Group string `json:"group"`
}

// OrgStartReadyParams is Start what's ready's ask: scope "mine", optionally
// narrowed to some workstreams, and dry_run to see the lists only.
type OrgStartReadyParams struct {
	OrgConn
	Scope       string   `json:"scope"`
	Workstreams []string `json:"workstreams,omitempty"`
	DryRun      bool     `json:"dry_run,omitempty"`
}

// OrgPlanStop is a stopped plan (api.PlanStop), its tasks passed whole.
type OrgPlanStop struct {
	Group     string            `json:"group"`
	StoppedBy json.RawMessage   `json:"stopped_by"`
	At        string            `json:"at"`
	Stopped   []json.RawMessage `json:"stopped"`
	Held      []string          `json:"held"`
}

// OrgTaskRuns are runs, newest first (api.TaskRuns).
type OrgTaskRuns struct {
	Runs []api.TaskRun `json:"runs"`
}

// OrgStartReady is api.StartReadyResult.
type OrgStartReady = api.StartReadyResult

func (s *OrgPlanStop) fill()          { s.Stopped, s.Held = nonNil(s.Stopped), nonNil(s.Held) }
func (r *OrgTaskRuns) fill()          { r.Runs = nonNil(r.Runs) }
func fillStartReady(r *OrgStartReady) { r.Started, r.LeftOut = nonNil(r.Started), nonNil(r.LeftOut) }

func orgPlanGroup(group string) (string, error) {
	g := strings.TrimSpace(group)
	if g == "" {
		return "", Errorf(CodeBadParams, "group names the plan")
	}
	return orgSegment("group", g)
}

func init() {
	methods["factory.org_workstream_plan_stop"] = filled(orgMethod[OrgPlanParams, OrgPlanStop]("factory.org_workstream_plan_stop", func(p OrgPlanParams) (OrgRequest, error) {
		path, err := orgTasksPath(p.WS)
		if err != nil {
			return OrgRequest{}, err
		}
		group, err := orgPlanGroup(p.Group)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/stop_plan", Body: api.TasksStopPlan{Group: group}}, nil
	}), func(s *OrgPlanStop) { s.fill() })
	methods["factory.org_workstream_task_runs"] = filled(orgMethod[OrgTaskParams, OrgTaskRuns]("factory.org_workstream_task_runs", func(p OrgTaskParams) (OrgRequest, error) {
		path, err := orgTaskPath(p.WS, p.ID)
		return OrgRequest{Method: http.MethodGet, Path: path + "/runs"}, err
	}), func(r *OrgTaskRuns) { r.fill() })
	methods["factory.org_workstream_plan_runs"] = filled(orgMethod[OrgPlanParams, OrgTaskRuns]("factory.org_workstream_plan_runs", func(p OrgPlanParams) (OrgRequest, error) {
		path, err := orgTasksPath(p.WS)
		if err != nil {
			return OrgRequest{}, err
		}
		group, err := orgPlanGroup(p.Group)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodGet, Path: path + "/runs?group=" + url.QueryEscape(group)}, nil
	}), func(r *OrgTaskRuns) { r.fill() })
	methods["factory.org_tasks_start_ready"] = filled(orgMethod[OrgStartReadyParams, OrgStartReady]("factory.org_tasks_start_ready", func(p OrgStartReadyParams) (OrgRequest, error) {
		if p.Scope != api.StartReadyMine {
			return OrgRequest{}, Errorf(CodeBadParams, `scope is "mine"`)
		}
		for _, ws := range p.Workstreams {
			if _, err := orgSegment("workstreams", ws); err != nil {
				return OrgRequest{}, err
			}
		}
		return OrgRequest{Method: http.MethodPost, Path: "/v1/tasks/start_ready", Body: api.StartReady{Scope: p.Scope, Workstreams: p.Workstreams, DryRun: p.DryRun}}, nil
	}), fillStartReady)
}
