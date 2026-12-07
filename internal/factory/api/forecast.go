package api

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/estimate"
)

// ── WHAT THE FLOOR WILL LIKELY ASK NEXT, AS AN ESTIMATE ─────────────────────
//
// The all-clear notice says what comes next while nothing waits on a person:
// the next approval a job will reach and the next runner slot a job will
// likely free. NEITHER IS A FACT. Each carries estimate true and its basis,
// and is left out when the floor has nothing to reckon it from.

// The bases a forecast names.
const (
	// ForecastBasisPipelineOrder is the next approve step in a job's own
	// steps, in order: a step that turns out not to apply is skipped then.
	ForecastBasisPipelineOrder = "pipeline_order"
	// ForecastBasisWallTime is the wall time similar finished jobs took
	// ([estimate.Book.For]), counted from when the job's run began.
	ForecastBasisWallTime = "similar_jobs_wall_time"
)

// QueueForecast is the floor's forecast; each part is absent when it cannot
// be reckoned. Hello word `factory.queue_forecast`.
type QueueForecast struct {
	NextApproval *ForecastApproval `json:"next_approval,omitempty"`
	NextRelease  *ForecastRelease  `json:"next_release,omitempty"`
}

// ForecastApproval is the approve step a running or queued job will likely
// reach first: StepsAway steps from where it is, waiting on Approver
// ("@handle", operator, or the job's person; absent when the job has none).
type ForecastApproval struct {
	Job       int    `json:"job"`
	Step      string `json:"step"`
	Approver  string `json:"approver,omitempty"`
	StepsAway int    `json:"steps_away"`
	Estimate  bool   `json:"estimate"`
	Basis     string `json:"basis"`
}

// ForecastRelease is the running job likely to free its runner slot first,
// between From and To, reckoned from N similar finished jobs. Machine is the
// runner machine it runs on, when known.
type ForecastRelease struct {
	Job      int       `json:"job"`
	Machine  string    `json:"machine,omitempty"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	N        int       `json:"n"`
	Estimate bool      `json:"estimate"`
	Basis    string    `json:"basis"`
}

// forecastOf reckons the floor's forecast at now; nil when neither part can
// be reckoned.
func forecastOf(items []factory.Item, book estimate.Book, now time.Time) *QueueForecast {
	var f QueueForecast
	for _, it := range items {
		state := factory.JobState(it)
		if state != "running" && state != "queued" {
			continue
		}
		if a, ok := nextApproval(it); ok && (f.NextApproval == nil || a.StepsAway < f.NextApproval.StepsAway) {
			f.NextApproval = &a
		}
		if state != "running" || it.Stream == nil || it.Stream.Started.IsZero() {
			continue
		}
		r, ok := book.For(it)
		if !ok || r.MinHi <= 0 {
			continue
		}
		from := it.Stream.Started.Add(time.Duration(r.MinLo * float64(time.Minute)))
		to := it.Stream.Started.Add(time.Duration(r.MinHi * float64(time.Minute)))
		// A job already past what similar jobs took has no forecast left.
		if to.Before(now) {
			continue
		}
		if from.Before(now) {
			from = now
		}
		if f.NextRelease == nil || to.Before(f.NextRelease.To) {
			f.NextRelease = &ForecastRelease{Job: it.ID, Machine: it.WorktreeMachine, From: from, To: to, N: r.N, Estimate: true, Basis: ForecastBasisWallTime}
		}
	}
	if f.NextApproval == nil && f.NextRelease == nil {
		return nil
	}
	return &f
}

// nextApproval is the first approve step ahead of where it is: after the
// current step for a running job, from the first step for a queued one.
func nextApproval(it factory.Item) (ForecastApproval, bool) {
	var names []string
	from := 0
	if s := it.Stream; s != nil && len(s.Phases) > 0 {
		for _, p := range s.Phases {
			names = append(names, p.Name)
		}
		from = s.Cur + 1
	} else {
		for _, st := range it.Stages {
			if st.On {
				names = append(names, st.Name)
			}
		}
	}
	for i := max(from, 0); i < len(names); i++ {
		k := factory.StageIndex(it.Stages, names[i])
		if k < 0 || !it.Stages[k].On || !factory.IsApprove(it.Stages[k]) {
			continue
		}
		who := factory.StageApprover(it, it.Stages[k])
		if who == "" {
			if p := it.Person(); p != "" {
				who = "@" + p
			}
		}
		return ForecastApproval{Job: it.ID, Step: names[i], Approver: who, StepsAway: i - from + 1, Estimate: true, Basis: ForecastBasisPipelineOrder}, true
	}
	return ForecastApproval{}, false
}
