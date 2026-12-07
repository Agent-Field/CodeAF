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

// Bounds of one organization learning run. Each call reads at most
// OrgLearnChunkBytes of admitted inputs, beside at most
// OrgLearnInstructionBytes of instructions and the Library's existing pages,
// and writes at most OrgLearnMaxTokens; a run makes at most OrgLearnMaxCalls
// calls. A quote prices every call at the full chunk and instructions.
const (
	OrgLearnChunkBytes       = 12000
	OrgLearnInstructionBytes = 4096
	OrgLearnMaxTokens        = 2048
	OrgLearnMaxCalls         = 50
)

// OrgLearningQuote is the priced estimate the operator approves before a run
// spends anything. It is bound to the policy it was made under (PolicyAt) and
// to the inputs it priced (InputRevision); either changing voids it.
type OrgLearningQuote struct {
	ID            string    `json:"id"`
	Model         string    `json:"model"`
	Calls         int       `json:"calls"`
	InputBytes    int       `json:"input_bytes"`
	CallUSD       float64   `json:"call_usd"`
	TotalUSD      float64   `json:"total_usd"`
	Prompt        float64   `json:"prompt_per_million"`
	Completion    float64   `json:"completion_per_million"`
	InputRevision string    `json:"input_revision"`
	PolicyAt      time.Time `json:"policy_at"`
	By            string    `json:"by"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// The states of a learning run.
const (
	OrgLearnRunning = "running"
	OrgLearnDone    = "done"
	OrgLearnStopped = "stopped"
)

// OrgLearningRun is the latest run: what it may spend, what it spent and what
// it wrote. Every page it writes is Held until the operator reviews it.
type OrgLearningRun struct {
	QuoteID    string    `json:"quote_id"`
	Model      string    `json:"model"`
	CapUSD     float64   `json:"cap_usd"`
	SpentUSD   float64   `json:"spent_usd"`
	Calls      int       `json:"calls"`
	CallsTotal int       `json:"calls_total"`
	Pages      int       `json:"pages"`
	State      string    `json:"state"`
	Reason     string    `json:"reason,omitempty"`
	By         string    `json:"by"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
}

// OrgLearningState is the quote waiting for approval and the latest run.
type OrgLearningState struct {
	Quote *OrgLearningQuote `json:"quote,omitempty"`
	Run   *OrgLearningRun   `json:"run,omitempty"`
}
