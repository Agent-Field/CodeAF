package api

import "time"

// OrgSetupFeed answers GET /v1/org/setup-feed: who set up what in the
// organization, newest first.
type OrgSetupFeed struct {
	Items []OrgSetupItem `json:"items"`
}

// OrgSetupItem is one person setting up one thing, or a run of the same
// kind of setup on one thing (Count): Kind is pipeline, crew, library, team,
// rule or project; SubjectID and SubjectName name the thing; Words say what
// was done, without the person ("added 2 agents to Q1 launch"); At is the
// newest of the run.
type OrgSetupItem struct {
	By          string    `json:"by"`
	At          time.Time `json:"at"`
	Kind        string    `json:"kind"`
	SubjectID   string    `json:"subject_id"`
	SubjectName string    `json:"subject_name,omitempty"`
	Count       int       `json:"count"`
	Words       string    `json:"words"`
}
