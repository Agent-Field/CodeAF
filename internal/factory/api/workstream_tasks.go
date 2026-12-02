package api

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A WORKSTREAM'S TASKS ON THE WIRE (Workstreams v5, SPEC §2.2) ──────────
//
//	GET   /v1/workstreams/{id}/tasks                    -> WorkstreamTasks: the kept tasks and every job of the workstream as a task
//	POST  /v1/workstreams/{id}/tasks                    TaskCreate -> WorkstreamTask (201)
//	GET   /v1/workstreams/{id}/tasks/{tid}              -> WorkstreamTask
//	PATCH /v1/workstreams/{id}/tasks/{tid}  If-Match:task rev  TaskPatchBody -> WorkstreamTask, 412 stale
//	GET   /v1/workstreams/{id}/tasks/{tid}/events       -> WorkstreamTaskEvents, oldest first
//	POST  /v1/workstreams/{id}/tasks/{tid}/answer       TaskAnswer -> WorkstreamTask; 409 when already answered
//	POST  /v1/workstreams/{id}/tasks/{tid}/comment      TaskComment -> WorkstreamTaskEvent (201)
//	POST  /v1/workstreams/{id}/tasks/start_all          TasksStartAll -> WorkstreamTasks, the tasks it started
//
// Reading needs view on the workstream; every write needs edit. Answering an
// Ask is its owner's (with Everyone, anyone who edits; after a day, also the
// workstream's fallback), and ticking a person task is its owner's alone. A
// Factory job's task ("job:<n>") is derived from the job: its state and Ask
// are the job's, and answering it answers the job through the job's own door
// and rules. Every change publishes workstream.changed with part "tasks" and
// the task's id.

// PartTasks is the part a task change names.
const PartTasks = "tasks"

// The task shapes are the factory's own.
type (
	WorkstreamTask      = factory.WorkstreamTask
	WorkstreamTaskEvent = factory.WorkstreamTaskEvent
	TaskCreate          = factory.TaskCreate
)

// TaskCrewDoerHeader is sent by app clients that can read the crew doer kind.
const TaskCrewDoerHeader = "X-Codeaf-Task-Crew-Doer"

// FeatureWorkstreamTaskActivity advertises the optional task-list journal summary.
const FeatureWorkstreamTaskActivity = "org_workstream_task_activity"

// TaskActivity is the last recorded entry's actor, kind and time.
type TaskActivity struct {
	At   string              `json:"at"`
	By   factory.TaskEventBy `json:"by"`
	Kind string              `json:"kind"`
}

// WorkstreamTasks is a list of tasks.
type WorkstreamTasks struct {
	Tasks    []WorkstreamTask        `json:"tasks"`
	Activity map[string]TaskActivity `json:"activity,omitempty"`
}

// WorkstreamTaskEvents is a task's thread.
type WorkstreamTaskEvents struct {
	Events []WorkstreamTaskEvent `json:"events"`
}

// TaskPatchBody is a task change: any subset of factory.TaskPatch's fields;
// "group": null and "ask": null clear those, "due": "" clears the date.
// move_to is the workstream to move it to (edit is needed on both).
type TaskPatchBody = map[string]any

// TaskAnswer answers a task's Ask: one of its options by id, or words.
type TaskAnswer struct {
	// Ask names which of the task's Asks is answered; absent, its own.
	Ask    string `json:"ask,omitempty"`
	Option string `json:"option,omitempty"`
	Text   string `json:"text,omitempty"`
}

// TaskViewSet is one person's view on someone else's Ask: Text "" takes it
// away.
type TaskViewSet struct {
	Ask  string `json:"ask"`
	Text string `json:"text"`
}

// DecisionReplace is the words a decision is replaced with.
type DecisionReplace struct {
	Text string `json:"text"`
}

// TaskComment adds a line to a thread (kind comment, the default; posted;
// request_note; worked; or offer with offer_for), or, with Offer, takes,
// dismisses or undoes an offer already there.
type TaskComment struct {
	factory.TaskNote
	Offer *TaskOfferSet `json:"offer,omitempty"`
	// AgentChat names the commenter's private chat with the mentioned named agent.
	AgentChat string `json:"agent_chat,omitempty"`
	Model     string `json:"model,omitempty"`
	Approval  string `json:"approval,omitempty"`
}

// TaskCommentEstimate quotes the named agent's turn and authorizes one matching comment.
type TaskCommentEstimate struct {
	USD       float64   `json:"usd"`
	Approval  string    `json:"approval"`
	ExpiresAt time.Time `json:"expires_at"`
}

// TaskOfferSet names an offer event and the state it moves to: "taken",
// "dismissed", or "open" to undo a take within its five seconds.
type TaskOfferSet struct {
	Event string `json:"event"`
	State string `json:"state"`
}

// TasksStartAll names the group whose up-next tasks start.
type TasksStartAll struct {
	Group string   `json:"group"`
	IDs   []string `json:"ids"`
}

// RequestableWorkstream is one workstream a person may send a request into:
// its name, whether they are in it, and who receives it (its owner of
// incoming work, absent when that is Everyone).
type RequestableWorkstream struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Parent   string             `json:"parent,omitempty"`
	In       bool               `json:"in"`
	Receiver *factory.PersonRef `json:"receiver,omitempty"`
	// Disposition is who a request sent there lands with, by the same rule
	// the send uses: "person" (Receiver, its owner of incoming work) or
	// "everyone" (it goes up for anyone in the workstream to take). Hello
	// feature requestable_disposition.
	Disposition string `json:"disposition,omitempty" enum:"person,everyone"`
	// Recipient is how a request lands: "person" (Receiver takes it),
	// "everyone" (the workstream's rule), or "none" (the saved owner can no
	// longer take it, so it lands with Everyone and no one in particular).
	Recipient string `json:"recipient" enum:"person,everyone,none"`
}

const (
	RecipientPerson   = "person"
	RecipientEveryone = "everyone"
	RecipientNone     = "none"
)

// RequestableWorkstreams is GET /v1/workstreams/requestable.
type RequestableWorkstreams struct {
	Workstreams []RequestableWorkstream `json:"workstreams"`
}

// RequestSent is what a request into a workstream answers: the task it
// became, by id, title and owner, and the whole task only to someone in it.
type RequestSent struct {
	ID     string                  `json:"id"`
	WS     string                  `json:"ws"`
	WSName string                  `json:"ws_name"`
	Title  string                  `json:"title"`
	Owner  factory.TaskOwner       `json:"owner"`
	Task   *factory.WorkstreamTask `json:"task,omitempty"`
}

// TaskTransfer names the person taking ownership of an existing task.
type TaskTransfer struct {
	OwnerID string `json:"owner_id"`
}

// TaskTransition closes a task with an optional reason.
type TaskTransition struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

// TaskFollow is a viewer's preference on a readable task.
type TaskFollow struct {
	On *bool `json:"on"`
}

// TaskFollowState reports the viewer's saved preference.
type TaskFollowState struct {
	Following bool `json:"following"`
}

// TaskRetry specifies the inputs approved for a new attempt on a failed task.
type TaskRetry struct {
	FileRequirements []string `json:"file_requirements,omitempty"`
	Model            string   `json:"model"`
	CapUSD           float64  `json:"cap_usd"`
	FileIDs          []string `json:"file_ids,omitempty"`
	Scope            string   `json:"scope"`
	QuoteID          string   `json:"quote_id,omitempty"`
}

type TaskRetryEstimate struct {
	QuoteID string `json:"quote_id"`
	// Model is the model the estimate priced and the retry is bound to.
	Model     string    `json:"model"`
	USD       float64   `json:"usd"`
	CapUSD    float64   `json:"cap_usd"`
	ExpiresAt time.Time `json:"expires_at"`
}

type TaskRetryResult struct {
	Task    WorkstreamTask           `json:"task"`
	Attempt factory.TaskRetryAttempt `json:"attempt"`
}

// JobRetry quotes a rerun of the job's recorded failed step.
type JobRetry struct {
	Rev     *int    `json:"rev"`
	Model   string  `json:"model"`
	CapUSD  float64 `json:"cap_usd"`
	QuoteID string  `json:"quote_id,omitempty"`
}

type TaskRetryOnFiles struct {
	Action string `json:"action"`
	TaskRetry
}

type TaskRetryTriggerState struct {
	ID    string `json:"id"`
	Rev   int    `json:"rev"`
	State string `json:"state"`
}
