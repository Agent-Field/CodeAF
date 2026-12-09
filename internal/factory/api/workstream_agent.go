package api

import (
	"github.com/Agent-Field/codeaf/internal/stepwire"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/replyrefs"
)

// ── AN ORGANIZATION WORKSTREAM'S AGENT ON ITS SERVER ───────────────────────
//
// While the operator runs the organization's workstream agents on its server
// (agent_runner "server", WAVE2.md §4.3), each workstream has one agent there,
// run with the organization's own model key. Each person who can edit the
// workstream has their own private conversation with it, which nobody else
// reads; one message of theirs is answered at a time.
//
//	GET    /v1/org/keys                              -> OrgKeyList (operator)
//	PUT    /v1/org/keys/{provider}   OrgKeyPut        -> OrgKey (operator); never answered back
//	DELETE /v1/org/keys/{provider}                    -> 204 (operator)
//	GET    /v1/workstreams/{id}/agent?since=<seq>     -> WorkstreamAgent (view)
//	POST   /v1/workstreams/{id}/agent/messages AgentMessageNew -> 202 WorkstreamAgent (edit)
//	POST   /v1/workstreams/{id}/agent/stop            -> WorkstreamAgent (edit)
//	POST   /v1/workstreams/{id}/agent/cards/{seq} AgentCardsAdd -> WorkstreamAgent (edit; the ticked cards become tasks, once)
//
// Events, heard only by the person whose conversation it is (person):
//
//	agent.entry {id, person, entry}  one new line of the conversation
//	agent.state {id, person, state, turn?, for?, since?}  the agent started, is stopping or is idle again

// The event kinds the server agent publishes.
const (
	EventAgentEntry = "agent.entry"
	EventAgentState = "agent.state"
)

// The kinds of line in an agent's conversation.
const (
	AgentEntryPerson = "person" // what someone asked; By is them
	AgentEntryAgent  = "agent"  // the agent's answer
	AgentEntryStep   = "step"   // one thing the agent did on the way (Tool, Failed)
	AgentEntryNote   = "note"   // the server saying what happened: stopped, spent its budget, could not reach the model
	AgentEntryCards  = "cards"  // tasks the agent proposes (Cards): nothing is made until the person adds them
)

// AgentCardsMost is how many task cards one proposal holds: a plan is five to
// eight deliverables, never more (session.WorkstreamPlanMost).
const AgentCardsMost = 8

// AgentCards is a proposal of tasks in the person's own conversation with
// the agent (v2 screen 8). NOTHING IS WRITTEN UNTIL THE PERSON ADDS THEM: they
// untick, change and press "Add N tasks", and only then are the tasks made,
// as them. Group is the plan's name when the cards are a plan (five or more).
type AgentCards struct {
	Group string      `json:"group,omitempty"`
	Tasks []AgentCard `json:"tasks"`
}

// AgentCard is one proposed task. DoneBy is "afi" or "person"; Person is the
// handle of the person who does it ("" is the person adding it). Owner is the
// handle of its owner ("" is the person adding it). WaitsOn are the 1-based
// numbers of earlier cards it waits on. Due is YYYY-MM-DD or empty.
type AgentCard struct {
	Title   string `json:"title"`
	Request string `json:"request"`
	DoneBy  string `json:"done_by"`
	Person  string `json:"person,omitempty"`
	Owner   string `json:"owner,omitempty"`
	Due     string `json:"due,omitempty"`
	WaitsOn []int  `json:"waits_on,omitempty"`
	// Checklist is the deliverable's steps, one line each (a task's
	// checklist once added).
	Checklist []string `json:"checklist,omitempty"`
}

// AgentCardsAdd is what the person adds: the ticked cards, as they changed
// them, in the proposal's order (WaitsOn then counts within these).
type AgentCardsAdd struct {
	Group string      `json:"group,omitempty"`
	Tasks []AgentCard `json:"tasks"`
}

// The states an agent is in.
const (
	AgentIdle     = "idle"
	AgentWorking  = "working"
	AgentStopping = "stopping"
)

// AgentEntry is one line of a workstream agent's conversation. Seq counts up
// from 1 per workstream; Turn names the message it belongs to.
type AgentEntry struct {
	UnfurlDismissed bool `json:"unfurl_dismissed,omitempty"`
	// References are real rows observed and named in this reply.
	References []replyrefs.Reference `json:"references,omitempty"`
	// Read are the rows (tasks, files, decisions, workstreams) the agent's
	// tools read since its last reply in this turn, on an agent line only:
	// the union over a conversation is its "Read" list (hello afi_read_rows).
	Read   []replyrefs.Reference `json:"read,omitempty"`
	Seq    int                   `json:"seq"`
	At     string                `json:"at"`
	Kind   string                `json:"kind" jsonschema:"enum=person,enum=agent,enum=step,enum=note,enum=cards"`
	By     string                `json:"by,omitempty"`
	Text   string                `json:"text"`
	Tool   string                `json:"tool,omitempty"`
	Failed bool                  `json:"failed,omitempty"`
	Turn   string                `json:"turn,omitempty"`
	// Cards is a cards line's proposal.
	Cards *AgentCards `json:"cards,omitempty"`
	// Took is the seq of the cards line a note says was added: a cards line
	// some later line took is done, and its button is gone.
	Took int `json:"took,omitempty"`
	// Tasks are the ids of the tasks an added note made, in order.
	Tasks []string `json:"tasks,omitempty"`
	// Files are the files a person's line was sent with.
	Files []AgentFileRef `json:"files,omitempty"`
	// AgentStepMeaning is a step line's meaning (hello turn_tool_meaning).
	AgentStepMeaning
}

// FeatureTurnToolMeaning says tool steps carry their meaning: the desktop's
// turn.tool rows and saved entries, and an organization agent's step lines.
const FeatureTurnToolMeaning = "turn_tool_meaning"

// AgentStepMeaning is what a step line means, read from its call by the
// engine's fixed rules (session.ToolStepMeaning), never by a model: where it
// looks (source), what it found, what it did for the person (effect, with
// undo and undo_rev for a creation afi.turn.undo takes back), what a failure
// means, and on the turn's first acting step the turn's intent. Every part
// is absent where the rules cannot read it.
type AgentStepMeaning struct {
	stepwire.StepMeaning
	Intent string `json:"intent,omitempty"`
}

// AgentState is what the agent is doing: For is whose message it is
// answering, Since when it started.
type AgentState struct {
	State string `json:"state" jsonschema:"enum=idle,enum=working,enum=stopping"`
	Turn  string `json:"turn,omitempty"`
	For   string `json:"for,omitempty"`
	Since string `json:"since,omitempty"`
}

// WorkstreamAgent is GET .../agent's answer: the agent's state, the lines
// after since (the newest AgentEntriesMost when since is 0), the last seq,
// and whether the caller may talk to it now. Cannot is the one sentence that
// says why not, empty when they can, and also empty for a reader who could
// never talk to it (view only), whose screen simply has no composer.
type WorkstreamAgent struct {
	ID string `json:"id"`
	// Chat is which of the person's chats this is (AgentChat.ID); empty is
	// the workstream's one Afi conversation.
	Chat string `json:"chat,omitempty"`
	AgentState
	Entries []AgentEntry `json:"entries"`
	Seq     int          `json:"seq"`
	CanTalk bool         `json:"can_talk"`
	Cannot  string       `json:"cannot,omitempty"`
	// Private is true from a server where each person has their own
	// conversation with the agent, which no one else reads.
	Private bool `json:"private,omitempty"`
	// Model is the model this server answers the caller's ordinary messages
	// on, and Effort the reasoning effort that model is configured with.
	// Both are said only to a caller who can talk to the agent and only when
	// this server answers; Effort is absent when the configured model names
	// none. Announced as [FeatureWorkstreamAgentModel].
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Sees is the engine's own statement of what this conversation's agent
	// reads and what it cannot, so a screen never guesses (hello
	// workstream_agent_sees).
	Sees AgentSees `json:"sees"`
	// LocalCannot is, for a chat run on its person's computer (Cannot is
	// the runs-elsewhere sentence), what stops a turn there: the project's
	// archive, pause or a spending limit it reached, "" when nothing does.
	// Absent for every other chat. Hello org_chat_run_on_caps.
	LocalCannot *string `json:"local_cannot,omitempty"`
}

// AgentSees names what a workstream's agent reads (Reads) and what is out of
// its reach (Not), as fixed words a screen phrases. Limited says the
// project's agent read scope narrows its files, repositories and collections
// to the ones chosen.
type AgentSees struct {
	Workstream string   `json:"workstream"`
	Reads      []string `json:"reads" enum:"tasks,files,decisions,your_chats_here,repositories,collections,web_pages_you_named"`
	Not        []string `json:"not" enum:"other_projects,your_mail,your_calendar,your_slack,other_peoples_chats,your_other_chats"`
	Limited    bool     `json:"limited,omitempty"`
}

// SeesOf is what a workstream's agent reads, from the workstream as kept.
func SeesOf(ws factory.OrgWorkstream) AgentSees {
	return AgentSees{
		Workstream: ws.ID,
		Reads:      []string{"tasks", "files", "decisions", "your_chats_here", "repositories", "collections", "web_pages_you_named"},
		Not:        []string{"other_projects", "your_mail", "your_calendar", "your_slack", "other_peoples_chats", "your_other_chats"},
		Limited:    ws.AgentReadScope != nil,
	}
}

// FeatureWorkstreamAgentModel advertises WorkstreamAgent's Model and Effort.
const FeatureWorkstreamAgentModel = "org_workstream_agent_model"

// AgentEntriesMost is how many lines one read answers.
const AgentEntriesMost = 200

// AgentMessageMost is the longest message a person may send the agent, in
// bytes.
const AgentMessageMost = 16 << 10

// AgentMessageNew is what a person says to the agent.
type AgentMessageNew struct {
	Text string `json:"text"`
	// TZ is the sender's time zone, an IANA name ("America/Toronto"), so the
	// agent reckons today's date and deadlines where they are. Optional.
	TZ string `json:"tz,omitempty"`
	// Chat names one of the sender's own chats (AgentChat.ID); empty is the
	// workstream's Afi conversation.
	Chat string `json:"chat,omitempty"`
	// Cards is true from an app that draws task cards: only then may the
	// agent propose tasks in its answer, so an app that cannot draw a card
	// never holds one it cannot add.
	Cards bool `json:"cards,omitempty"`
	// A planning message supplies an approved quote. Ordinary messages use the
	// tool-capable chat runner and its configured model.
	PlanningQuoteID  string `json:"planning_quote_id,omitempty"`
	PlanningApproved bool   `json:"planning_approved,omitempty"`
	// Model and Approval send a priced message ([FeatureAgentMessageEstimate]):
	// Model is the model the turn runs on, and Approval the approval of an
	// [AgentMessageEstimate] for this exact text, chat and model. The turn is
	// held to the quoted USD. On the estimate itself Approval is absent.
	Model    string `json:"model,omitempty"`
	Approval string `json:"approval,omitempty"`
	// Files are ids of this workstream's files the sender can read, sent with
	// the message (hello chat_message_files): the person's line keeps them
	// and the agent's turn is told their names and ids. At most
	// AgentMessageFilesMost; no folders, nothing deleted.
	Files []string `json:"files,omitempty"`
}

// FeatureAgentMessageEstimate advertises POST .../agent/messages/estimate and
// AgentMessageNew's Model and Approval.
const FeatureAgentMessageEstimate = "org_agent_message_estimate"

// AgentMessageEstimateBasis says how an [AgentMessageEstimate] is reckoned.
const AgentMessageEstimateBasis = "model_rates_turn_allowance"

// AgentMessageEstimate prices one message to a project's agent before it is
// sent, without running a model. USD is an estimate (Estimate is always true)
// reckoned by Basis: the model's listed rates over a fixed turn allowance
// plus the message. It is also the bound the approved turn is held to: the
// turn stops rather than spend past it. Approval authorizes one send of the
// same text, chat and model until ExpiresAt.
type AgentMessageEstimate struct {
	USD       float64   `json:"usd"`
	Model     string    `json:"model"`
	Estimate  bool      `json:"estimate"`
	Basis     string    `json:"basis"`
	Approval  string    `json:"approval"`
	ExpiresAt time.Time `json:"expires_at"`
}

// AgentMessageFilesMost is how many files one message carries.
const AgentMessageFilesMost = 10

// FeatureChatMessageFiles is the hello word of a server whose agent messages
// take files.
const FeatureChatMessageFiles = "chat_message_files"

// AgentFileRef is one file a person's line carried: its id and its name when
// it was sent.
type AgentFileRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type AfiPlanningQuoteRequest struct {
	Text string `json:"text"`
	Chat string `json:"chat,omitempty"`
	Seq  *int   `json:"seq"`
}

type AfiPlanningQuote struct {
	QuoteID   string    `json:"quote_id"`
	Model     string    `json:"model"`
	USD       float64   `json:"usd"`
	Seq       int       `json:"seq"`
	Rev       int       `json:"rev"`
	ExpiresAt time.Time `json:"expires_at"`
}

// AgentEvent is agent.entry's and agent.state's body. Person is whose
// conversation it is; only they hear it.
type AgentEvent struct {
	ID     string      `json:"id"`
	Person string      `json:"person,omitempty"`
	Chat   string      `json:"chat,omitempty"`
	Entry  *AgentEntry `json:"entry,omitempty"`
	*AgentState
}

// OrgKey is one of the organization's model keys as a screen may see it:
// the provider, its last four characters (empty for a key too short to hide
// anything), and who set it when. THE KEY ITSELF IS NEVER ANSWERED.
type OrgKey struct {
	Provider string `json:"provider"`
	Last4    string `json:"last4"`
	SetAt    string `json:"set_at"`
	SetBy    string `json:"set_by"`
}

// OrgKeyList is GET /v1/org/keys's answer, and Providers the ones a key may
// be kept for.
type OrgKeyList struct {
	Keys      []OrgKey `json:"keys"`
	Providers []string `json:"providers"`
}

// OrgKeyPut is the key the operator hands the server.
type OrgKeyPut struct {
	Key string `json:"key"`
}

// ── A TASK'S WORKING CONVERSATION ──────────────────────────────────────────
//
// A task Afi works on the server runs in a seat of its own, and what it says
// and does there is the task's Working conversation: EVERYONE WHO CAN SEE THE
// WORKSTREAM READS IT (OWNER-DECISIONS 2026-11-17 §8). The task's owner and
// whoever started the run steer it there, and a steer is read by everyone too.
// Afi's pane and a person's own chats stay private; only typing on a task is
// shared.
//
//	GET  /v1/workstreams/{id}/tasks/{tid}/work?since=<seq>   -> TaskWork (view)
//	POST /v1/workstreams/{id}/tasks/{tid}/work/messages TaskSteerNew -> 202 TaskWork (owner or starter: into the run going, a revision run on a done Afi task, or an agent's cut-off work started again with them as its direction)
//
// Event, heard by everyone who can see the workstream:
//
//	task.work {id, task, entry?, state?}  one new line of the run, or the run started or ended

// EventTaskWork is one line of a task's run, or a change to whether it runs.
const EventTaskWork = "task.work"

// TaskWork is a task's Working conversation as the caller reads it: whether a
// run is going (State working, For is who started it), the lines after since
// (the newest AgentEntriesMost when since is 0), and the last seq. CanSteer is
// whether the caller may steer it now: a run is going, and they own the task
// or started the run. Steerer is whether they would be allowed while one is.
type TaskWork struct {
	ID   string `json:"id"`
	Task string `json:"task"`
	AgentState
	Entries  []AgentEntry `json:"entries"`
	Seq      int          `json:"seq"`
	CanSteer bool         `json:"can_steer"`
	Steerer  bool         `json:"steerer,omitempty"`
	// CanRevise is whether the caller's words would start a revision run now:
	// the task is Afi's and done, nothing is working, and they may steer it.
	CanRevise bool `json:"can_revise,omitempty"`
	// CanDirect is whether the caller's words would start the cut-off work
	// again with a direction now: an agent does the task and it was stopped,
	// interrupted, failed or did not report back, nothing is working, and they
	// may steer it.
	CanDirect bool `json:"can_direct,omitempty"`
	// USD is what every run of this task has spent; absent while nothing has.
	USD float64 `json:"usd,omitempty"`
	// Chat is the person's conversation that took the task up itself (marked
	// it running from one of its turns) rather than a Start: absent when no
	// conversation did. Entries above stay the task's own run.
	Chat *TaskWorkChat `json:"chat,omitempty"`
}

// TaskWorkPrivateChat is TaskWorkChat.Private for a reader the conversation
// is not shared with: they learn the task is worked in a private chat, and
// nothing else of it.
const TaskWorkPrivateChat = "private_chat"

// TaskWorkChat is a person's conversation working a task, as one reader may
// read it. A reader the conversation is not shared with reads Private alone.
type TaskWorkChat struct {
	// Person is whose conversation it is; Chat is one of their chats, empty
	// for their Afi conversation; Agent is the named agent it talks to.
	Person string `json:"person,omitempty"`
	Chat   string `json:"chat,omitempty"`
	Agent  string `json:"agent,omitempty"`
	// Turn is the turn working the task now, or the last one that did, and
	// Since when the conversation first took the task up (RFC 3339).
	Turn  string `json:"turn,omitempty"`
	Since string `json:"since,omitempty"`
	// Working is whether Turn is going now.
	Working bool `json:"working,omitempty"`
	// Entries are the conversation's lines from the turns that worked the
	// task, after the read's since (the conversation's own seq), and Seq the
	// conversation's last.
	Entries []AgentEntry `json:"entries,omitempty"`
	Seq     int          `json:"seq,omitempty"`
	// Private is why the reader reads nothing more: TaskWorkPrivateChat.
	Private string `json:"private,omitempty"`
}

// TaskSteerNew is one steer: words to the agent working the task, which
// everyone in the workstream reads.
type TaskSteerNew struct {
	Text string `json:"text"`
}

// TaskWorkEvent is task.work's body.
type TaskWorkEvent struct {
	ID    string      `json:"id"`
	Task  string      `json:"task"`
	Entry *AgentEntry `json:"entry,omitempty"`
	*AgentState
	// Chat says the task was tied to a person's conversation or that the
	// conversation's turn started or ended (TaskWorkChat without Entries);
	// ChatEntry is one line of that conversation's turn. Both reach only
	// those the conversation is shared with.
	Chat      *TaskWorkChat `json:"chat,omitempty"`
	ChatEntry *AgentEntry   `json:"chat_entry,omitempty"`
}
