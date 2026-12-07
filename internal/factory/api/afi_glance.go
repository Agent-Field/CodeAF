package api

import (
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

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
	// LikelyNext are the running tasks with a ranged AsksBy forecast that the
	// person would answer, soonest first (hello afi_glance_forecast).
	LikelyNext []AfiGlanceTask `json:"likely_next,omitempty"`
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
	// DoneBy forecasts when a running task finishes and AsksBy when it first
	// asks, each from finished history only (hello afi_glance_forecast).
	DoneBy *AfiForecast `json:"done_by,omitempty"`
	AsksBy *AfiForecast `json:"asks_by,omitempty"`
}

// AfiForecast is a range read off recorded history, never a model's guess:
// the 10th to the 90th percentile of N comparable finished observations
// added to this run's start, clamped to now. Estimate is always true, so the
// desk labels it as one. Below AfiForecastMin observations Earliest and
// Latest are absent and Reason says why; N still counts what there is.
type AfiForecast struct {
	Estimate bool             `json:"estimate"`
	Earliest string           `json:"earliest,omitempty"`
	Latest   string           `json:"latest,omitempty"`
	Reason   string           `json:"reason,omitempty"`
	Basis    AfiForecastBasis `json:"basis"`
}

// AfiForecastBasis names what the range was read from. Kind is "run_timings"
// (fresh runs, start to Done) or "ask_timings" (fresh runs, start to their
// first own Ask); Cohort is "owner_order": the same owner and standing order
// (or ad hoc work) in the same workstream. N is how many observations.
type AfiForecastBasis struct {
	Kind   string `json:"kind" enum:"run_timings,ask_timings"`
	Cohort string `json:"cohort"`
	N      int    `json:"n"`
}

// AfiForecastMin is how many observations a range needs, as Factory's
// estimates (EF1) need five finished jobs.
const AfiForecastMin = 5

// AfiForecastNoHistory is Reason below AfiForecastMin.
const AfiForecastNoHistory = "Not enough history yet"

// ForecastOf reads samples into a forecast for a run that started at started.
func ForecastOf(kind string, started, now time.Time, samples []time.Duration) *AfiForecast {
	out := &AfiForecast{Estimate: true, Basis: AfiForecastBasis{Kind: kind, Cohort: "owner_order", N: len(samples)}}
	if len(samples) < AfiForecastMin {
		out.Reason = AfiForecastNoHistory
		return out
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	at := func(p int) time.Time {
		t := started.Add(sorted[(len(sorted)-1)*p/100])
		if t.Before(now) {
			return now
		}
		return t
	}
	out.Earliest = at(10).UTC().Format(time.RFC3339)
	out.Latest = at(90).UTC().Format(time.RFC3339)
	return out
}
