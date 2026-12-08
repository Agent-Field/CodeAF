package factory

// TaskRunRecord is one run of a task, kept when the run starts and closed
// when it ends (E3): when it started and ended, how it ended, how many steps
// it took, what it spent by the existing metering, and who did it. A run that
// is going has no EndedAt; its Steps, USD and LastActivityAt are what it has
// done so far, so a reader can show elapsed time and tell a run that has gone
// quiet. Times are RFC 3339 in UTC; zero counts are absent (the emptiness law).
type TaskRunRecord struct {
	ID    string `json:"id"`
	WS    string `json:"ws"`
	Task  string `json:"task"`
	Group string `json:"group,omitempty"`
	// Doer is who did the run: Afi, a named agent or crew, or a chat's agent.
	Doer TaskDoneBy `json:"doer"`
	// StartedBy is the handle whose rights the run worked with.
	StartedBy string `json:"started_by,omitempty"`
	StartedAt string `json:"started_at"`
	EndedAt   string `json:"ended_at,omitempty"`
	// Outcome is the task's state when the run ended (done, failed, needs,
	// stopped, up_next, interrupted, no_report, wont_do), or RunContinued when
	// another run carries the task on (an answer that came as it ended, a
	// retry after a model error). Empty while the run is going.
	Outcome string `json:"outcome,omitempty"`
	// DurationS is EndedAt less StartedAt, in whole seconds, once ended.
	DurationS int     `json:"duration_s,omitempty"`
	Steps     int     `json:"steps,omitempty"`
	USD       float64 `json:"usd,omitempty"`
	// LastActivityAt is the run's last step or spend.
	LastActivityAt string `json:"last_activity_at,omitempty"`
}

// RunContinued is a run's outcome when another run carries its task on.
const RunContinued = "continued"

// RunTimeLayout is how a run record writes its times: RFC 3339 in UTC with a
// fixed nine-digit fraction, so the kept strings sort as the times do.
const RunTimeLayout = "2006-01-02T15:04:05.000000000Z"
