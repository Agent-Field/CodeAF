package api

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ForViewer adds facts that depend on the authenticated caller, never on UI state.
func ForViewer(job *Job, it factory.Item, viewer string) {
	job.Following = factory.IsFollowing(it, viewer)
	job.Dismissed = factory.IsDismissed(it, viewer)
	if job.State == StateNeedsYou && it.Person() != "" && factory.NormalizeHandle(viewer) != it.Person() {
		job.WaitingFor = "@" + it.Person()
	}
	job.BriefSeen = factory.BriefSeenBy(it, viewer)
}

// NewJob keeps hand-off metadata in the binary; the app sends no store shape.
type NewJob struct {
	Repo         string             `json:"repo"`
	Title        string             `json:"title"`
	Text         string             `json:"text"`
	Source       string             `json:"source,omitempty"`
	FromRef      *factory.SourceRef `json:"from_ref,omitempty"`
	Assignee     *string            `json:"assignee,omitempty"`
	Start        string             `json:"start,omitempty"`
	Pipeline     string             `json:"pipeline,omitempty"`
	Issue        bool               `json:"issue,omitempty"`
	Autostart    bool               `json:"autostart,omitempty"`
	HandoffQuote string             `json:"handoff_quote,omitempty"`

	Group     string   `json:"group,omitempty"`
	Milestone string   `json:"milestone,omitempty"`
	Budget    *float64 `json:"budget,omitempty"`
	SplitFrom *int     `json:"split_from,omitempty"`
	// Workstream is the organization workstream the new job is made in: the
	// caller must be able to edit it, and the job joins it in the same
	// request. A job on a repository the caller reads only because the
	// organization turned it on must name one.
	Workstream string `json:"workstream,omitempty"`
	// FromTask names a task of Workstream this job takes the place of
	// (hello factory.job_from_task): the job's task keeps the task's owner,
	// waits, due date, heading and thread, and what waited on the task waits
	// on the job. Only someone who may change who does the task hands it, and
	// never one that runs or is done; it is refused before the job is made.
	FromTask string `json:"from_task,omitempty"`
	// Folder is a folder on the factory's own computer that holds a git
	// repository, in place of Repo: the job works in its own worktree off it
	// and finishes on a local branch ([factory.FolderOf]). Only a Personal
	// factory, one that lists [factory.FeatureLocalFolder], takes it.
	Folder string `json:"folder,omitempty"`
}

const (
	FeatureChatHandoffStart = "factory.chat_handoff.start_now"
	ChatHandoffQuotePath    = "/v1/jobs/handoff-quote"
)

type ChatHandoffQuote struct {
	ID        string    `json:"quote_id"`
	CapUSD    float64   `json:"cap_usd"`
	ExpiresAt time.Time `json:"expires_at"`
}

// JobAction carries the read a person acted on so mutations can reject stale pages.
type JobAction struct {
	Expect *Expect `json:"expect,omitempty"`
}

// BriefSeenRequest is the Brief revision the caller saw. It carries no
// expect: a seen mark changes nothing another reader sees, and the factory
// keeps the job's version as it was.
type BriefSeenRequest struct {
	Rev int `json:"rev"`
}

type AssigneeRequest struct {
	Assignee string  `json:"assignee"`
	Expect   *Expect `json:"expect,omitempty"`
}

// FollowRequest switches the caller's following of a job. On is required, so
// a body that forgot it is refused rather than read as off. It carries no
// expect: following changes nothing another reader sees, and the factory
// keeps the job's version as it was.
type FollowRequest struct {
	On *bool `json:"on"`
}

// StepEditsRequest uses the same bounded edit language as the job's manager.
// Remove takes steps out of this job by name; Move puts one after another, or
// first. Neither touches the repository's pipeline.
type StepEditsRequest struct {
	Add      []StepAddition    `json:"add,omitempty"`
	Label    map[string]string `json:"label,omitempty"`
	Ask      map[string]string `json:"ask,omitempty"`
	Thinking map[string]string `json:"thinking,omitempty"`
	// Max maps a conversation step's name to how many tries it gets, 1 to 3.
	// Only the job's person sends it.
	Max map[string]int `json:"max,omitempty"`
	// Model maps a step name to the model it runs on for this job; "" gives
	// it back to the job's model. Only the job's person sends it.
	Model  map[string]string `json:"model,omitempty"`
	On     []string          `json:"on,omitempty"`
	Skip   []string          `json:"skip,omitempty"`
	Remove []string          `json:"remove,omitempty"`
	Move   []StepMove        `json:"move,omitempty"`
	Why    string            `json:"why,omitempty"`
	Expect *Expect           `json:"expect,omitempty"`
}

// StepMove is one step moved in one job: Step is its name, and After the step
// it now goes after. After is required, and "" puts it first, so a move that
// forgot its place is refused rather than read as first.
type StepMove struct {
	Step  string  `json:"step"`
	After *string `json:"after"`
}

type StepAddition struct {
	Step  StepDef `json:"step"`
	After string  `json:"after,omitempty"`
}

type StepEdits struct {
	Factory Factory  `json:"factory"`
	Steps   []Step   `json:"steps"`
	Version int      `json:"version,omitempty"`
	Lines   []string `json:"lines"`
}

// PipelinePRRequest asks the factory to open a pull request that changes only
// .codeaf/factory.yaml, as the signed-in caller, over GitHub's REST API.
// With PR set it instead commits the file onto that OPEN pull request's head
// branch. Reviewers are NOT supported yet: a request naming them is refused as
// an unknown JSON field rather than ignored.
type PipelinePRRequest struct {
	Text  string `json:"text"`
	Title string `json:"title,omitempty"`
	// Body is the pull request description; empty gets a short default.
	Body string `json:"body,omitempty"`
	// Branch is the relative name of the NEW branch to create. An empty name
	// gets a codeaf/pipeline- suggestion. It is never silently renamed, and
	// an existing branch or the repository's default branch is refused.
	Branch string `json:"branch,omitempty"`
	// ExpectedBaseSHA is the 40-hex COMMIT the draft started from. When it is
	// not the default branch's tip right now, nothing is written.
	ExpectedBaseSHA string `json:"expected_base_sha,omitempty"`
	// PR is the number of an OPEN pull request of this repository, from one of
	// its own branches into its default branch, to add one commit to instead of
	// opening a new one. Branch, Body and ExpectedBaseSHA are refused with it.
	PR int `json:"pr,omitempty"`
	// ExpectedHeadSHA, with PR, is the 40-hex commit the pull request's head
	// was when the draft started. When the head has moved, nothing is written.
	ExpectedHeadSHA string `json:"expected_head_sha,omitempty"`
}

// PipelinePR outcomes. "opened" and "updated" carry a pull request; "unchanged"
// means the default branch (or, with PR, that pull request's head, which it
// then carries) already holds these bytes and nothing was written.
const (
	PipelinePROpened    = "opened"
	PipelinePRUnchanged = "unchanged"
	PipelinePRUpdated   = "updated"
	PipelinePRRefused   = "refused"
	PipelinePRNotOpened = "not_opened"
	PipelinePRUnknown   = "unknown"
)

// PipelinePRResult is the pull request GitHub confirmed: a positive number
// and the canonical https://github.com/<owner>/<repo>/pull/<number> URL.
type PipelinePRResult struct {
	Number  int    `json:"number"`
	URL     string `json:"url"`
	Branch  string `json:"branch"`
	Base    string `json:"base"`
	BaseSHA string `json:"base_sha"`
	HeadSHA string `json:"head_sha,omitempty"`
}

// PipelinePRResponse is a success: outcome "opened" or "updated" (PR set, and
// HeadSHA the new commit), or "unchanged".
// Note is display text only.
type PipelinePRResponse struct {
	Factory Factory           `json:"factory"`
	Outcome string            `json:"outcome"`
	PR      *PipelinePRResult `json:"pr,omitempty"`
	BaseSHA string            `json:"base_sha,omitempty"`
	Note    string            `json:"note"`
}

// PipelinePRFailure is the flow's non-2xx body. Shared authentication,
// visibility and JSON validation may instead return the ordinary API error.
// Outcome is refused (GitHub or the
// factory said no before any write), not_opened (a definitive failure) or
// unknown (a write whose effect cannot be known; check GitHub, do not retry
// blindly). BranchLeft is true when this call created, or may have created,
// Branch on GitHub. The factory never deletes a remote branch.
type PipelinePRFailure struct {
	Factory      Factory `json:"factory"`
	Error        string  `json:"error"`
	Reason       string  `json:"reason,omitempty"`
	Outcome      string  `json:"outcome"`
	Stage        string  `json:"stage"`
	GitHubStatus int     `json:"github_status,omitempty"`
	Branch       string  `json:"branch,omitempty"`
	BranchLeft   bool    `json:"branch_left"`
	RequestID    string  `json:"request_id"`
}

type Issue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Body   string `json:"body,omitempty"`
}

type Issues struct {
	Factory Factory `json:"factory"`
	Issues  []Issue `json:"issues"`
}

type JobRead struct {
	Factory Factory `json:"factory"`
	Job
}

type JobCreated struct {
	ClientID string  `json:"client_id,omitempty"`
	Factory  Factory `json:"factory"`
	ID       int     `json:"id"`
}

type ActionResult struct {
	Factory Factory `json:"factory"`
}

// JobHandOff is the saved source of a job, never an app-owned store document.
type JobHandOff struct {
	Factory Factory            `json:"factory"`
	ID      string             `json:"id"`
	Title   string             `json:"title"`
	Brief   string             `json:"brief"`
	Repo    string             `json:"repo"`
	FromRef *factory.SourceRef `json:"from_ref,omitempty"`
	NotNow  bool               `json:"not_now"`
}

// StatePresentation contains the copy the binary derives from the run's facts.
type StatePresentation struct {
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

// JobControls contains only actions this caller can use on this host.
type JobControls struct {
	StopStep       bool `json:"stop_step"`
	RerunStep      bool `json:"rerun_step"`
	EditSteps      bool `json:"edit_steps"`
	ChangeAssignee bool `json:"change_assignee"`
	Sync           bool `json:"sync"`
	Timeline       bool `json:"timeline"`
	// GiveBack is the takeover bar and its Give back: a person has this job
	// (manual) and it has not ended. AN ENDED JOB IS NOBODY'S TO GIVE BACK.
	// Close and Reject keep manual set, because that mark is what keeps
	// every automation and old worker report off the job, and the control
	// door refuses a finished job; a desk that drew the bar from manual alone
	// offered Give back on a rejected job (live A+B run 2, D1).
	GiveBack bool `json:"give_back"`
}

// ServiceRoute publishes the person routes implemented by the factory service.
type ServiceRoute struct {
	Method   string
	Path     string
	Request  any
	Response any
}

var ServiceRoutes = []ServiceRoute{
	{"GET", "/v1/jobs/{id}", nil, JobRead{}},
	{"GET", "/v1/queue", nil, Queue{}},
	{"POST", "/v1/jobs/{id}/steps/{sid}/stop", JobAction{}, ActionResult{}},
	{"POST", "/v1/jobs/{id}/steps/{sid}/rerun", JobAction{}, ActionResult{}},
	{"POST", "/v1/jobs/{id}/assignee", AssigneeRequest{}, ActionResult{}},
	{"POST", "/v1/jobs/{id}/sync", JobAction{}, ActionResult{}},
	{"POST", "/v1/jobs/{id}/issue_comment", IssueCommentRequest{}, IssueCommentPosted{}},
	{"POST", "/v1/jobs/{id}/brief_seen", BriefSeenRequest{}, ActionResult{}},
	{"GET", "/v1/jobs/{id}/step-edits", nil, StepEdits{}},
	{"POST", "/v1/jobs/{id}/step-edits", StepEditsRequest{}, StepEdits{}},
	{"GET", "/v1/jobs/{id}/hand-off/{card}", nil, JobHandOff{}},
	{"GET", "/v1/jobs/{id}/brief", nil, JobBrief{}},
	{"POST", "/v1/jobs/{id}/brief/begin", BriefBeginRequest{}, BriefBegin{}},
	{"POST", "/v1/jobs/{id}/brief/keep", BriefKeepRequest{}, BriefKept{}},
	{"GET", "/v1/jobs/{id}/brief/spots/{spot}", nil, JobBriefSpot{}},
	{"POST", "/v1/jobs/{id}/hand-off/{card}/not-now", JobAction{}, ActionResult{}},
	{"POST", "/v1/jobs/{id}/follow", FollowRequest{}, ActionResult{}},
	// Public acts on the job's own pull request (acts.go).
	{"POST", "/v1/jobs/{id}/" + ActVerb, ActsRequest{}, ActsAnswer{}},
	{"POST", "/v1/jobs/{id}/" + ActsApproveVerb, ActsApproveRequest{}, ActsAnswer{}},
	{"POST", "/v1/jobs/{id}/" + ActsDeclineVerb, ActsDeclineRequest{}, ActsAnswer{}},
	{"GET", "/v1/repos/{owner}/{repo}/pipeline/edit-source", nil, PipelineEditSource{}},
	{"GET", "/v1/repos/{owner}/{repo}/pipeline/last-change", nil, PipelineLastChange{}},
	{"GET", "/v1/repos/{owner}/{repo}/read", nil, RepoRead{}},
	{"GET", "/v1/repos/{owner}/{repo}/pipeline/prs", nil, PipelinePRs{}},
	{"POST", "/v1/repos/{owner}/{repo}/pipeline/open-pr", PipelinePRRequest{}, PipelinePRResponse{}},
	{"GET", "/v1/repos/{owner}/{repo}/pipeline/factory-copy", nil, PipelineCopyAnswer{}},
	{"PUT", "/v1/repos/{owner}/{repo}/pipeline/factory-copy", PipelineCopyRequest{}, PipelineCopyAnswer{}},
	{"DELETE", "/v1/repos/{owner}/{repo}/pipeline/factory-copy", PipelineCopyRequest{}, PipelineCopyAnswer{}},
	{"GET", "/v1/pipeline-library", nil, PipelineLibraryAnswer{}},
	{"PUT", "/v1/pipeline-library", PipelineLibraryRequest{}, PipelineLibraryAnswer{}},
	{"POST", "/v1/issues", NewJob{}, JobCreated{}},
	{"GET", "/v1/issues", nil, Issues{}},
	{"POST", "/v1/jobs", NewJob{}, JobCreated{}},
	{"DELETE", "/v1/auth/device", DevicePoll{}, ActionResult{}},
	{"POST", "/v1/github/poll", nil, ActionResult{}},
}

// JobBrief is GET /v1/jobs/{id}/brief: the job's newest brief version (its
// stub, made from engine data alone, before any is kept), the reader's status
// of it, and the keys that changed since the rev the caller saw (`?since=`),
// or since the version before when the caller names none. Failure and
// FailedAfter say why and after which step the last write failed, while
// Status is failed.
type JobBrief struct {
	Factory          Factory              `json:"factory"`
	Job              int                  `json:"job"`
	Status           string               `json:"status"`
	Failure          string               `json:"failure,omitempty"`
	FailureKind      string               `json:"failure_kind,omitempty"`
	FailureDetail    string               `json:"failure_detail,omitempty"`
	FailedAfter      string               `json:"failed_after,omitempty"`
	Since            int                  `json:"since,omitempty"`
	Brief            factory.BriefVersion `json:"brief"`
	VerdictBehind    bool                 `json:"verdict_behind"`
	ChangedSinceSeen []string             `json:"changed_since_seen"`
	// ReadDue says a write now would be a paid read of the issue before work
	// ([factory.BriefReadable]): the job has not worked, has not ended and its
	// issue is not too thin to read. A page offers "Write the brief" on it.
	ReadDue bool `json:"read_due,omitempty"`
	// ReadPrice is what one such read typically costs on this factory
	// ([factory.FirstReadPrice]), for that button: only while ReadDue, and
	// only once one has run; absent otherwise.
	ReadPrice float64 `json:"read_price,omitempty"`
}

// BriefBeginRequest is POST /v1/jobs/{id}/brief/begin: why the brief may be
// written now (factory.BriefTriggers).
type BriefBeginRequest struct {
	Trigger string `json:"trigger"`
}

// BriefBegin is the factory's answer to a write: Skip says why none begins
// (unchanged, cost, writing); otherwise System and Input are the writer's
// prompt and the job as it reads it, and Hash names those inputs for the
// keep that ends the write.
type BriefBegin struct {
	Factory Factory `json:"factory"`
	Job     int     `json:"job"`
	Skip    string  `json:"skip,omitempty"`
	Hash    string  `json:"hash,omitempty"`
	System  string  `json:"system,omitempty"`
	Input   string  `json:"input,omitempty"`
}

// BriefKeepRequest is POST /v1/jobs/{id}/brief/keep: the writer's answer
// (Draft, the model's JSON as it came) or why there is none (Failure), with
// what the call cost. The factory checks the draft against the job itself.
type BriefKeepRequest struct {
	Hash    string  `json:"hash"`
	Model   string  `json:"model,omitempty"`
	CostUSD float64 `json:"cost_usd,omitempty"`
	Draft   string  `json:"draft,omitempty"`
	Failure string  `json:"failure,omitempty"`
	// FailureDetail are the failure's safe words for a person, kept apart
	// from its code ([internal/stated]); never an upstream body.
	FailureDetail string `json:"failure_detail,omitempty"`
}

// BriefKept is the job's brief after a write ended: Kept says a new version
// was kept, and Drops are the draft's parts its check dropped.
type BriefKept struct {
	JobBrief
	Kept  bool                `json:"kept"`
	Drops []factory.BriefDrop `json:"drops"`
}

// JobBriefSpot is GET /v1/jobs/{id}/brief/spots/{spot}: one spot of the
// job's newest brief (Rev) with its hunks from the job's change and the
// writer's notes on them.
type JobBriefSpot struct {
	Factory     Factory            `json:"factory"`
	Job         int                `json:"job"`
	Rev         int                `json:"rev"`
	Spot        string             `json:"spot"`
	File        string             `json:"file"`
	Symbol      string             `json:"symbol,omitempty"`
	Why         string             `json:"why"`
	Lines       int                `json:"lines"`
	Hunks       []factory.SpotHunk `json:"hunks"`
	Annotations []factory.SpotNote `json:"annotations"`
	Truncated   bool               `json:"truncated,omitempty"`
}
