package api

import "time"

type AttentionResult struct {
	Next *Attention `json:"next,omitempty"`
}

type Attention struct {
	WorkID         string     `json:"work_id"`
	JobID          int        `json:"job_id,omitempty"`
	Kind           string     `json:"kind"`
	Gate           string     `json:"gate,omitempty"`
	AskID          string     `json:"ask_id,omitempty"`
	Waiting        bool       `json:"waiting"`
	Observations   int        `json:"observations"`
	EstimateReason string     `json:"estimate_reason,omitempty"`
	Earliest       *time.Time `json:"earliest,omitempty"`
	Latest         *time.Time `json:"latest,omitempty"`
}
