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
