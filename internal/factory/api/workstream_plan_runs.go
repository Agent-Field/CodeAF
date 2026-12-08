package api

import "github.com/Agent-Field/codeaf/internal/factory"

// ── STOP A PLAN, ITS RUNS, AND START WHAT IS READY (E2, E3, E8) ───────────
//
//	POST /v1/workstreams/{id}/tasks/stop_plan     TasksStopPlan -> PlanStop
//	GET  /v1/workstreams/{id}/tasks/{tid}/runs    -> TaskRuns, the task's runs, newest first
//	GET  /v1/workstreams/{id}/tasks/runs?group=g  -> TaskRuns, the plan's runs, newest first
//	POST /v1/tasks/start_ready                    StartReady -> StartReadyResult
//
// Stop the plan needs edit on the workstream, and each running task it stops
// needs its owner or whoever looks after the workstream, as Stop on one task
// does; it is all or nothing. A Factory job of the plan stops at the Factory
// and is left running. Only a person's Start all of the whole plan lifts the
// hold; it starts again the tasks the stop stopped that are still stopped,
// with what is up next and ready. Reading runs needs view. Start what's ready
// starts, as the caller, every ready task in scope across the projects they
// can edit, under the same limits, budgets and refusals as Start; with
// dry_run it answers the same lists and starts nothing; a start the doer
// refuses at the moment of starting (busy, say) is listed as left out by the
// real call only.

// FeatureTaskPlanRuns is the hello word for the routes above.
const FeatureTaskPlanRuns = "org_task_plan_runs"

// TasksStopPlan names the plan (its group id) to stop.
type TasksStopPlan struct {
	Group string `json:"group"`
}

// PlanStop is a stopped plan: who stopped it and when (the first stop's, on
// a repeat), the tasks this call stopped (none on a repeat), and the plan's
// up-next tasks that now wait for the plan's Start.
type PlanStop struct {
	Group     string            `json:"group"`
	StoppedBy factory.PersonRef `json:"stopped_by"`
	At        string            `json:"at"`
	Stopped   []WorkstreamTask  `json:"stopped"`
	Held      []string          `json:"held"`
}

// TaskRun is one run of a task: factory.TaskRunRecord.
type TaskRun = factory.TaskRunRecord

// TaskRuns are runs, newest first.
type TaskRuns struct {
	Runs []TaskRun `json:"runs"`
}

// StartReady asks to start what is ready across projects. Scope is "mine":
// tasks the caller owns, and tasks their own agents do. Workstreams, when
// given, narrows it to those projects. DryRun answers the lists only.
type StartReady struct {
	Scope       string   `json:"scope"`
	Workstreams []string `json:"workstreams,omitempty"`
	DryRun      bool     `json:"dry_run,omitempty"`
}

// The scopes StartReady takes.
const StartReadyMine = "mine"

// Why a task was left out of Start what's ready.
const (
	LeftOutWaitsOn       = "waits_on"       // waits on unfinished tasks (WaitsOn names them)
	LeftOutPerson        = "person"         // a person does it by hand
	LeftOutFactory       = "factory"        // a Factory job starts at the Factory
	LeftOutNeedsDoer     = "needs_doer"     // its agent is no longer on the project
	LeftOutPlanStopped   = "plan_stopped"   // its plan was stopped; start the plan to go on
	LeftOutOverBudget    = "over_budget"    // a budget or monthly limit is reached
	LeftOutAgentPaused   = "agent_paused"   // the project's agent is paused
	LeftOutNoRunner      = "no_runner"      // the server cannot run agents (no model key)
	LeftOutNeedsApproval = "needs_approval" // an agent asked: a person approves the start
	LeftOutNotAllowed    = "not_allowed"    // the caller cannot edit the project
	LeftOutBusy          = "busy"           // a run is already going on it
	LeftOutRefused       = "refused"        // the start was refused for another reason (Detail)
)

// ReadyTask is one task in a StartReadyResult.
type ReadyTask struct {
	WS     string `json:"ws"`
	WSName string `json:"ws_name"`
	ID     string `json:"id"`
	Title  string `json:"title"`
	Group  string `json:"group,omitempty"`
	// Queued is a start over the run limits (3 at once in a project, 10 in
	// the organization): it waits for a place. Place is its place once
	// started; a dry run gives none.
	Queued bool `json:"queued,omitempty"`
	Place  int  `json:"place,omitempty"`
	// Reason and Detail say why a task was left out; WaitsOn names the
	// unfinished tasks it waits on.
	Reason  string   `json:"reason,omitempty"`
	Detail  string   `json:"detail,omitempty"`
	WaitsOn []string `json:"waits_on,omitempty"`
}

// StartReadyResult is what Start what's ready started (or, on a dry run,
// would start) and what it left out, each in project then task order.
type StartReadyResult struct {
	DryRun  bool        `json:"dry_run"`
	Started []ReadyTask `json:"started"`
	LeftOut []ReadyTask `json:"left_out"`
}
