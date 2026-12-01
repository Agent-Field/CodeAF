package api

import "github.com/Agent-Field/codeaf/internal/factory"

// AfiGlance is GET /v1/afi/glance?timezone=…: Afi's Today aside for the
// signed-in person, read without a model and never recorded. Counts and
// Running are the person's own tasks (theirs, or everyone's) in the live
// workstreams they are in; OrderRuns are today's standing-order runs in those
// workstreams, whoever holds them. A job's task counts as its task does.
type AfiGlance struct {
	// Date is today in Timezone (YYYY-MM-DD).
	Date      string              `json:"date"`
	Timezone  string              `json:"timezone"`
	Counts    AfiGlanceCounts     `json:"counts"`
	OrderRuns []AfiGlanceOrderRun `json:"order_runs"`
	Running   []AfiGlanceTask     `json:"running"`
}

// AfiGlanceCounts is where the person's tasks stand. NeedsYou and Running are
// now; FinishedToday is done today; DidntFinishToday is failed, interrupted
// or never reported back, last changed today; UpNext waits to start.
type AfiGlanceCounts struct {
	NeedsYou         int `json:"needs_you"`
	Running          int `json:"running"`
	FinishedToday    int `json:"finished_today"`
	DidntFinishToday int `json:"didnt_finish_today"`
	UpNext           int `json:"up_next"`
}

// AfiGlanceOrderRun is one standing-order run made today and the state of
// the task it made.
type AfiGlanceOrderRun struct {
	Workstream string `json:"workstream"`
	Order      string `json:"order"`
	OrderTitle string `json:"order_title,omitempty"`
	Run        int64  `json:"run"`
	Task       string `json:"task"`
	Title      string `json:"title"`
	State      string `json:"state"`
	At         string `json:"at"`
}

// AfiGlanceTask is one running task with its right-side facts, each when
// known: a job's step and what it has spent, or an Afi run's live facts (what
// it is doing, its steps and spend, since when), and when it last changed.
type AfiGlanceTask struct {
	Workstream string              `json:"workstream"`
	ID         string              `json:"id"`
	Title      string              `json:"title"`
	Step       string              `json:"step,omitempty"`
	SpendUSD   *float64            `json:"spend_usd,omitempty"`
	Run        *factory.TaskRunNow `json:"run,omitempty"`
	UpdatedAt  string              `json:"updated_at"`
}
