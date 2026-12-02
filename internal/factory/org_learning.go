package factory

import "time"

// ── WHAT THE ORGANIZATION'S LIBRARY MAY LEARN FROM ─────────────────────────
//
// Learning stays opt-in (OWNER-DECISIONS §5): an organization's Library
// learns nothing until its operator switches this policy on. The policy
// names the sources it admits and, for chats, the workstreams whose chats it
// may read. It never admits a private workstream or a person's own space
// (OWNER-DECISIONS §6, §8). Every page learning writes waits for review
// before anyone reads it: ReviewFirst is always true.

// The sources an organization's learning may read.
const (
	OrgLearnChats = "chats"
	OrgLearnJobs  = "jobs"
	OrgLearnDrive = "drive"
)

// OrgLearningSources is every source, in the order the policy lists them.
var OrgLearningSources = []string{OrgLearnChats, OrgLearnJobs, OrgLearnDrive}

// OrgLearning is the stored policy.
type OrgLearning struct {
	On      bool     `json:"on"`
	Sources []string `json:"sources,omitempty"`
	// Workstreams are the workstreams whose chats learning may read.
	Workstreams []string `json:"workstreams,omitempty"`
	// DriveFolder is the one Google Drive folder learning reads, with its
	// name when set, through DriveBy's own read-only Drive grant.
	DriveFolder string    `json:"drive_folder,omitempty"`
	DriveName   string    `json:"drive_name,omitempty"`
	DriveBy     string    `json:"drive_by,omitempty"`
	SetBy       string    `json:"set_by,omitempty"`
	SetAt       time.Time `json:"set_at,omitzero"`
}
