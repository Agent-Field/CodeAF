package api

// ── AN ORGANIZATION'S AGENTS ON THE WIRE (factory/org_agent.go) ────────────

// OrgAgent is one agent as its reader may see it. Instructions are sent to
// its person, and to everyone once it is on the organization's list or the
// operator is deciding on it; a workstream's people read its name only.
type OrgAgent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Handle is how the organization @mentions it: lowercase, unique among
	// its agents, set once (hello org_agent.handle).
	Handle       string `json:"handle,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	Owner        string `json:"owner"`
	OwnerName    string `json:"owner_name,omitempty"`
	Crew         bool   `json:"crew,omitempty"`
	// Roster is "" (only its person knows it), "asked" (waiting for the
	// operator) or "org" (on the organization's list).
	Roster string `json:"roster,omitempty"`
	Team   string `json:"team,omitempty"`
	// Mine is true for the caller's own.
	Mine bool `json:"mine,omitempty"`
	// Workstreams are the ids of the workstreams it is shared into, for its
	// person only.
	Workstreams []string `json:"workstreams,omitempty"`
	// Uses is how many chats anyone started with it; UsedAt is when the
	// caller last did (hello org_agent_uses).
	Uses   int    `json:"uses,omitempty"`
	UsedAt string `json:"used_at,omitempty"`
	// Model is the model this agent's chats run on: the organization's one
	// model on this server, the same for every role. Absent when the server
	// cannot run agents (no runner or no key).
	Model     string `json:"model,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// OrgAgentList is GET /v1/agents: the caller's own, the organization's list,
// and for the operator the ones waiting for them.
type OrgAgentList struct {
	Agents []OrgAgent `json:"agents"`
}

// OrgAgentNew is POST /v1/agents.
type OrgAgentNew struct {
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
	Team         string `json:"team,omitempty"`
}

// OrgAgentPatch is PATCH /v1/agents/{id}: what is sent changes.
type OrgAgentPatch struct {
	Name         *string `json:"name,omitempty"`
	Instructions *string `json:"instructions,omitempty"`
	Team         *string `json:"team,omitempty"`
}

// OrgAgentRosterPut is PUT /v1/agents/{id}/roster. Its person asks (true)
// or takes it off (false); the operator approves (true) or declines (false).
type OrgAgentRosterPut struct {
	On bool `json:"on"`
}

// AgentRef names an agent where it is used: a chat, a workstream's list.
type AgentRef struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Handle string `json:"handle,omitempty"`
}

// WorkstreamAgentRow is one agent a workstream lists under People and rules ›
// Agents, the list a task's doer is picked from. Kind is "agent"; From says
// how it came: "space" (shared by its person from their space) or "org" (from
// the organization's list).
type WorkstreamAgentRow struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Handle    string `json:"handle,omitempty"`
	Kind      string `json:"kind"`
	From      string `json:"from"`
	Owner     string `json:"owner"`
	OwnerName string `json:"owner_name,omitempty"`
	Team      string `json:"team,omitempty"`
	By        string `json:"by"`
	At        string `json:"at"`
}

// WorkstreamAgentList is GET /v1/workstreams/{id}/agents.
type WorkstreamAgentList struct {
	Agents []WorkstreamAgentRow `json:"agents"`
}

// The limits on an agent.
const (
	OrgAgentNameMost         = 60
	OrgAgentInstructionsMost = 8000
	OrgAgentsPerPersonMost   = 100
	WorkstreamAgentsMost     = 50
)

// OrgCrew is one crew as GET /v1/crews reads it: an agent whose person brought
// helpers into its chat. It is read by whoever could already know it (its
// person, everyone once it is on the organization's list, the operator while
// it waits on them) and by a person who sees a project it works in. It never
// carries the crew's instructions or helper brief.
type OrgCrew struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Owner     string `json:"owner"`
	OwnerName string `json:"owner_name,omitempty"`
	// StartedBy is the person who started the crew: only a chat's own person
	// brings helpers into it, so it is always the crew's person.
	StartedBy string `json:"started_by"`
	// StartedAt is when the crew started (RFC 3339); absent for a crew made
	// before the server recorded it.
	StartedAt string `json:"started_at,omitempty"`
	// Projects are the live projects it works in that the caller sees.
	Projects []OrgCrewProject `json:"projects"`
	// Chat is the crew's conversation (read through its resource), for its
	// person only.
	Chat string `json:"chat,omitempty"`
	Mine bool   `json:"mine,omitempty"`
	// Messages is how many messages (the person's and the agent's) the
	// crew's conversation holds, on GET /v1/crews/{crew} only: a count to
	// everyone who may read the crew, never what they say. Absent when the
	// conversation cannot be found.
	Messages *int `json:"messages,omitempty"`
	// LastActivityAt is when the crew last did anything (RFC 3339): its
	// conversation's latest entry, or when it started when nothing has been
	// said since. Absent when neither is known.
	LastActivityAt string `json:"last_activity_at,omitempty"`
}

// OrgCrewProject names a project a crew works in.
type OrgCrewProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// OrgCrewList is GET /v1/crews.
type OrgCrewList struct {
	Crews []OrgCrew `json:"crews"`
	// Agents is how many agents the listed crews hold: each crew is its
	// agent and the helper it brought, and neither is in another crew.
	Agents *int `json:"agents,omitempty"`
}
