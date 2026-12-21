package api

// ── MY SPACE ────────────────────────────────────────────────────────────────
//
// Inside an organization each person has their own space (serve/myspace.go):
// their pages, canvases and chats about the organization's work, kept and run
// on the organization's server with its key and charged to the organization
// under their name. Only they see it. The operator sees totals: what each
// person's space spent this month and how many things it holds, never a name,
// an owner's item or a word of what it says.

// MySpace is GET /v1/myspace's answer: the caller's own space, made on first
// read. Workstream is the space as a workstream (space true), so its files,
// canvases and chats are read with the workstream methods.
type MySpace struct {
	Workstream Workstream `json:"workstream"`
	// LimitUSD is what one person's space may spend in a calendar month (UTC);
	// SpentUSD is what this one has spent this month. AtLimit is true once
	// SpentUSD has reached LimitUSD: its chats then take no more messages.
	LimitUSD float64 `json:"limit_usd"`
	SpentUSD float64 `json:"spent_usd"`
	AtLimit  bool    `json:"at_limit,omitempty"`
}

// MySpaceTotals is GET /v1/myspace/totals's answer, the operator's view of
// every person's space: totals only.
type MySpaceTotals struct {
	// Month is the calendar month the spend is for, "2026-11".
	Month    string          `json:"month"`
	LimitUSD float64         `json:"limit_usd"`
	People   []MySpacePerson `json:"people"`
}

// MySpacePerson is one person's space as the operator sees it: who, what it
// spent this month, and how many things it holds (documents, files, canvases
// and chats together). Nothing else about it is answered.
type MySpacePerson struct {
	Person   string  `json:"person"`
	Name     string  `json:"name,omitempty"`
	SpentUSD float64 `json:"spent_usd"`
	Items    int     `json:"items"`
	AtLimit  bool    `json:"at_limit,omitempty"`
}

// MySpaceLimitPut is PUT /v1/myspace/limit's body: the operator's
// per-person monthly limit, in US dollars. Zero stops every space's chats.
type MySpaceLimitPut struct {
	LimitUSD float64 `json:"limit_usd"`
}

// MySpaceLimitDefaultUSD is a person's monthly limit until the operator sets
// one.
const MySpaceLimitDefaultUSD = 20.0

// MySpaceLimitMostUSD is the highest monthly limit the operator may set.
const MySpaceLimitMostUSD = 10000.0

// AgentChat is one of a person's own chats with a workstream's agent on the
// server, beside the one Afi conversation every workstream has. What is said
// in it is private to the person, like Afi's conversation: nobody else reads
// it. In a shared workstream, others see its OtherChat row only when the chat
// is shared with them or the organization's policy makes new chats visible.
type AgentChat struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// State is the agent's state in this chat (AgentIdle, AgentWorking,
	// AgentStopping).
	State     string `json:"state"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// Agent is the named agent this chat talks to (org_agents.go); absent is
	// Afi. Its name is read fresh, so a renamed agent reads renamed.
	Agent       *AgentRef            `json:"agent,omitempty"`
	AlwaysOn    bool                 `json:"always_on,omitempty"`
	AlwaysOnRev int                  `json:"always_on_rev,omitempty"`
	Actions     *AgentChatRowActions `json:"actions,omitempty"`
	Crew        bool                 `json:"crew,omitempty"`
	// LiveTool is the latest reported tool in the caller's active turn.
	LiveTool string `json:"live_tool,omitempty"`
	// MessageCount is the chat's messages: what the person asked and what the
	// agent answered, not its steps or notes. Hello org_chat_message_count.
	MessageCount int `json:"message_count"`
	// DayCapUSD is the chat's own daily cap, set when it was made; absent
	// when it has none. Hello org_chat_day_cap.
	DayCapUSD *float64 `json:"day_cap_usd,omitempty"`
	// Model is the model chosen when the chat was made, absent for the
	// server's. Hello org_chat_model.
	Model string `json:"model,omitempty"`
	// RunOn is "runner:<id>" when the chat's person chose to run it on one
	// of their own computers, absent when it runs on the server. Hello
	// org_chat_run_on.
	RunOn string `json:"run_on,omitempty"`
	// Task links this caller's coding chat to an assigned task in this project.
	Task string `json:"task,omitempty"`
	// Parts are the models the chat's parts use, as the server would run
	// them now: ChatPartAnswer for its turns, ChatPartPlanning for a planning
	// quote and its turn. A part with no model is left out. Hello
	// org_chat_parts.
	Parts []AgentChatPart `json:"parts,omitempty"`
}

// AgentChatPart is one part of a chat and the model it uses.
type AgentChatPart struct {
	Part  string `json:"part"`
	Model string `json:"model"`
}

// The parts a chat names.
const (
	ChatPartAnswer   = "answer"
	ChatPartPlanning = "planning"
)

// AgentChatList is GET /v1/workstreams/{id}/chats's answer: the caller's own
// chats there, newest change first.
type AgentChatList struct {
	Actions *AgentChatActions `json:"actions,omitempty"`
	Chats   []AgentChat       `json:"chats"`
	// Others are the chats of other people in this workstream that the
	// caller may see, metadata only. A chat is private to its owner and the
	// people it is shared with unless the organization's policy says new chats
	// start otherwise, so a private chat is not here. Always empty in a space.
	Others []OtherChat `json:"others"`
	// Hidden counts the other people's chats in this workstream the caller
	// may not see (P07): a number only, never a title, owner or time. Zero in
	// a space, and for an agent or bot caller.
	Hidden int `json:"hidden"`
	// Coding are the coding chats (hosted chats) filed in this project that
	// the caller may view under each chat's own access. Filing is a link: the
	// chat's access, shares and sandbox stay its own. Absent when none are.
	Coding []CodingChat `json:"coding,omitempty"`
}

// CodingChat is a coding chat filed in a project, as a row of its project's
// chat list: metadata only, never a line of what is said.
type CodingChat struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Owner     string `json:"owner"`
	OwnerName string `json:"owner_name,omitempty"`
	// State is what the chats' host says ("running" or "suspended"), absent
	// when it could not be asked.
	State        string `json:"state,omitempty"`
	LastActivity string `json:"last_activity,omitempty"`
}

// HostedChatProject is POST and GET /v1/hosted/sessions/{id}/project: the
// project a coding chat is filed in, "" for none.
type HostedChatProject struct {
	ID      string `json:"id"`
	Project string `json:"project"`
}

// OtherChat is another person's chat as someone it is shared with sees it
// ("Lena's chat: Onboarding emails · Working"). It carries its title, its
// owner, its state and its last activity, and never a line of what is said.
// ID matches the chat_id on the tasks and files it made, so a row can open
// them.
type OtherChat struct {
	ID         string `json:"id"`
	Workstream string `json:"workstream"`
	Title      string `json:"title"`
	Owner      string `json:"owner"`
	OwnerName  string `json:"owner_name,omitempty"`
	// State is AgentIdle, AgentWorking or AgentStopping.
	State        string `json:"state"`
	LastActivity string `json:"last_activity"`
}

// AgentChatNew is POST /v1/workstreams/{id}/chats's body. An empty title is
// filled from the chat's first message.
type AgentChatNew struct {
	Title string `json:"title,omitempty"`
	// Task opens or resumes the caller's private runner chat for this task.
	Task string `json:"task,omitempty"`
	// Agent is the id of a named agent to talk to instead of Afi: one of the
	// caller's own in their space, or one the workstream lists.
	Agent string `json:"agent,omitempty"`
	// DayCapUSD is the most this chat may spend in one UTC day, beside every
	// other limit it already runs under: more than 0 and at most
	// AgentChatDayCapMostUSD. Absent, the chat has no cap of its own.
	DayCapUSD *float64 `json:"day_cap_usd,omitempty"`
	// Skills, when sent, are the organization skills the chat keeps instead
	// of the organization's new-chat defaults; [] keeps none. Each must be a
	// skill the organization provisioned and the workstream's team allows.
	Skills *[]string `json:"skills,omitempty"`
	// Model is the model this chat answers on, "" for the server's. The
	// server's model route rules still decide whether a turn may use it.
	// Hello org_chat_model.
	Model string `json:"model,omitempty"`
	// RunOn is where the chat runs: "server" (or "") for the organization's
	// server, or "runner:<id>" for one of the caller's own registered
	// runners. Hello org_chat_run_on.
	RunOn string `json:"run_on,omitempty"`
}

// AgentChatDayCapMostUSD is the largest daily cap a chat may be made with.
const AgentChatDayCapMostUSD = 1000

// AgentChatSkillsMost is how many skills a chat may be started with.
const AgentChatSkillsMost = 64

// ChatRunOnServer and ChatRunOnRunnerPrefix spell AgentChatNew.RunOn.
const (
	ChatRunOnServer       = "server"
	ChatRunOnRunnerPrefix = "runner:"
)

// ChatRunsElsewhereWords is the pane's cannot for a chat run on its person's
// computer. That computer runs the chat's turns only while cannot is exactly
// this sentence.
const ChatRunsElsewhereWords = "This chat runs on your computer. Open it there to talk to it."

// ChatAgentRunsOnServerWords is a run_on chat's local_cannot when its agent
// is someone else's and not on the organization's list: that agent lends a
// project its name, never its instructions, so it runs only on the server.
const ChatAgentRunsOnServerWords = "This chat’s agent is someone else’s, and its instructions stay on the organization’s server. Start a chat on the server with it, or choose your own agent or one on the organization’s list for a chat on your computer."

// ChatAgentDeletedWords is a run_on chat's local_cannot when its agent was
// deleted: there are no instructions left to run it with, here or anywhere.
const ChatAgentDeletedWords = "This chat’s agent was deleted. Start a new chat to keep working."

// DeletedAgentName is the name a chat row gives an agent that was deleted
// (its ref keeps the id and no handle), so the chat stays readable.
const DeletedAgentName = "An agent that was deleted"

// AgentChatsMost is how many chats one person keeps in one workstream.
const AgentChatsMost = 500

// AgentChatTitleMost is the longest title a chat may have, in bytes.
const AgentChatTitleMost = 120

// AgentChatProject makes a project and moves the caller's chat into it.
type AgentChatProject struct {
	Name string `json:"name"`
}

// AgentChatActions advertises mutations supported by this server.
type AgentChatActions struct {
	Move     bool `json:"move"`
	Project  bool `json:"project"`
	AlwaysOn bool `json:"always_on"`
	Crew     bool `json:"crew"`
}

type AgentChatRowActions struct {
	Delete    bool `json:"delete,omitempty"`
	AlwaysOff bool `json:"always_off"`
}

type AgentChatAlwaysOff struct {
	Chat     string `json:"chat"`
	AlwaysOn bool   `json:"always_on"`
}

const FeatureChatAlwaysOff = "org_workstream_chat_always_off"

// AgentChatCrew is the crew's name, manager instructions and helper brief.
type AgentChatCrew struct {
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
	Helper       string `json:"helper"`
}

// FeatureWorkChatCounts advertises the organization's own-chat count read.
const FeatureWorkChatCounts = "org_work_chat_counts"

// FeatureChatLiveTool advertises the optional own-chat active tool field.
const FeatureChatLiveTool = "org_chat_live_tool"

// WorkChatCounts is the caller's own server chats in active, visible projects
// and their own space. Running includes chats still stopping.
type WorkChatCounts struct {
	Total   int `json:"total"`
	Running int `json:"running"`
}

// OrgMonthlyCapMaxUSD is the largest organization cap the operator may save.
const OrgMonthlyCapMaxUSD = 1_000_000

// OrgMonthlyCapPut sets the UTC calendar-month limit. Zero stops new spend.
type OrgMonthlyCapPut struct {
	LimitUSD *float64 `json:"limit_usd"`
}

// OrgMonthlyCap is visible only to operators. The cap is absent until set.
type OrgMonthlyCap struct {
	Month    string   `json:"month"`
	LimitUSD *float64 `json:"limit_usd,omitempty"`
	SpentUSD float64  `json:"spent_usd"`
	AtLimit  bool     `json:"at_limit"`
}

// ChatRunOnState is what a runner chat's computer says of it: POST
// /v1/workstreams/{id}/chats/{chat}/state takes State (AgentWorking or
// AgentIdle) and answers it with TTL, the seconds a working lasts unless said
// again. Hello org_chat_run_on_state.
type ChatRunOnState struct {
	State string `json:"state"`
	TTL   int    `json:"ttl_s,omitempty"`
}

// ChatPayer is GET /v1/me/chat-payer's answer: who pays for one kind of chat
// the caller is about to talk in, and what stops it now. Kind is
// ChatPayerProject (a chat in a project, or in the caller's own space when no
// project was named) or ChatPayerCoding (a hosted chat with its own computer).
type ChatPayer struct {
	Kind string `json:"kind"`
	// Model is what the chat answers on, "" when this server cannot say (a
	// coding chat's model is chosen where it runs).
	Model string `json:"model,omitempty"`
	// Key is ChatPayerKeyOrg or ChatPayerKeyOwn: the organization's model key,
	// or the caller's own stored one.
	Key string `json:"key"`
	// Limit is the monthly limit the chat counts against, absent when none
	// applies or the caller may not read it. The organization's cap is never
	// told here.
	Limit *ChatPayerLimit `json:"limit,omitempty"`
	// Cannot is the one sentence that says why the chat takes no message now,
	// absent when it can.
	Cannot string `json:"cannot,omitempty"`
	// Admins are who can raise the limit this answer names, the caller left
	// out: the operator for the caller's own monthly limit (only the operator
	// sets it), and for a project's limit the project's owner and the operator
	// when the policy lets the operator edit the project. A member named an
	// administrator is not among them unless the project is theirs.
	Admins []string `json:"admins"`
}

// ChatPayerLimit is one monthly limit as a chat's payer reads it. Of is
// ChatPayerOfYou (the caller's own monthly limit) or ChatPayerOfProject.
type ChatPayerLimit struct {
	Of       string  `json:"of"`
	LimitUSD float64 `json:"limit_usd"`
	SpentUSD float64 `json:"spent_usd"`
	// Month is the calendar month (UTC) the spend is for, "2026-12".
	Month   string `json:"month"`
	AtLimit bool   `json:"at_limit"`
}

// The words of a ChatPayer.
const (
	ChatPayerProject   = "project"
	ChatPayerCoding    = "coding"
	ChatPayerKeyOrg    = "org"
	ChatPayerKeyOwn    = "own"
	ChatPayerOfYou     = "you"
	ChatPayerOfProject = "project"
)
