package api

// JobsPaused is POST /v1/jobs/pause-all's per-job result.
type JobsPaused struct {
	Paused  []int             `json:"paused"`
	Refused []JobPauseRefusal `json:"refused"`
}

// JobPauseRefusal is a visible job the single-job pause refused.
type JobPauseRefusal struct {
	Job    int    `json:"job"`
	Reason string `json:"reason"`
}

// JobsResumed is POST /v1/jobs/resume-all's per-job result.
type JobsResumed struct {
	Resumed []int             `json:"resumed"`
	Refused []JobPauseRefusal `json:"refused"`
}
