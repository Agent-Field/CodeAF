package api

import "regexp"

const (
	FeatureJobCreateStatus  = "job_create_status"
	JobCreateClientIDHeader = "X-Codeaf-Create-Client-ID"
)

var jobCreateClientID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidJobCreateClientID(id string) bool { return jobCreateClientID.MatchString(id) }

type JobCreateStatus struct {
	State    string `json:"state"`
	Job      int    `json:"job,omitempty"`
	ClientID string `json:"client_id"`
}
