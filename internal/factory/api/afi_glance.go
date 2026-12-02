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
	// DidntFinish are the tasks DidntFinishToday counts, newest first, with
	// their last step (the right-side fact, e.g. "2 of 3 formats").
	DidntFinish []AfiGlanceTask `json:"didnt_finish"`
	// NeedsYouBy splits NeedsYou by workstream, most first.
	NeedsYouBy []AfiGlanceWorkstreamCount `json:"needs_you_by"`
	// Day is a rule-based verdict on the day from Counts; no model reads it.
	Day AfiDay `json:"day"`
	// You is the signed-in person: handle and, when known, their name.
	You AfiGlanceYou `json:"you"`
}

type AfiGlanceYou struct {
	Handle string `json:"handle"`
	Name   string `json:"name,omitempty"`
}

type AfiGlanceWorkstreamCount struct {
	Workstream string `json:"workstream"`
	Count      int    `json:"count"`
}

// AfiDay words the day from the counts alone. Load is how much is open now
// (needs you + running + up next): light under 5, steady under 12, heavy
// from 12. Track: on_track when nothing failed today and nothing waits on
// the person; behind when what failed today is at least a third of what
// finished today, or more than 3; mostly_on_track otherwise.
type AfiDay struct {
	Load  string `json:"load" enum:"light,steady,heavy"`
	Track string `json:"track" enum:"on_track,mostly_on_track,behind"`
}

const (
	AfiDayLoadLight     = "light"
	AfiDayLoadSteady    = "steady"
	AfiDayLoadHeavy     = "heavy"
	AfiDayOnTrack       = "on_track"
	AfiDayMostlyOnTrack = "mostly_on_track"
	AfiDayBehind        = "behind"
)

// DayOf is the verdict for counts.
func DayOf(c AfiGlanceCounts) AfiDay {
	out := AfiDay{Load: AfiDayLoadLight, Track: AfiDayMostlyOnTrack}
	switch open := c.NeedsYou + c.Running + c.UpNext; {
	case open >= 12:
		out.Load = AfiDayLoadHeavy
	case open >= 5:
		out.Load = AfiDayLoadSteady
	}
	switch failed := c.DidntFinishToday; {
	case failed == 0 && c.NeedsYou == 0:
		out.Track = AfiDayOnTrack
	case failed > 3 || (failed > 0 && failed*3 >= c.FinishedToday):
		out.Track = AfiDayBehind
	}
	return out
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
