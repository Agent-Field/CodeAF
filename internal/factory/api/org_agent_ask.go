package api

// ── ASKING AN ORGANIZATION'S AGENT FROM A PLACE OUTSIDE THE ORGANIZATION ───
//
// A person working somewhere the organization's server does not keep (a
// canvas on their own computer) reaches one of the organization's agents as
// themselves: the message goes into a chat of their own with that agent, kept
// in their space, under every rule a chat in their space has (factory/serve
// org_agent_ask.go).

// FeatureOrgAgentsAsk is the hello word for GET /v1/agents/reachable and
// POST /v1/agents/{id}/ask.
const FeatureOrgAgentsAsk = "org.agents.ask"

// OrgAgentPlaceCanvas is the one kind of place an ask comes from today.
const OrgAgentPlaceCanvas = "canvas"

// OrgAgentPlaceMost is the longest id, name, frame or node an ask's place
// carries, in bytes.
const OrgAgentPlaceMost = 120

// OrgAgentPlace is where the person was when they asked. Name, Frame and
// Node are words the person sees (a canvas's title, a frame's name, the thing
// in it); the agent reads them, never an id it could open.
type OrgAgentPlace struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Frame string `json:"frame,omitempty"`
	Node  string `json:"node,omitempty"`
}

// OrgAgentAsk is POST /v1/agents/{id}/ask.
type OrgAgentAsk struct {
	Text  string        `json:"text"`
	Place OrgAgentPlace `json:"place"`
	// TZ is the sender's time zone, an IANA name. Optional.
	TZ string `json:"tz,omitempty"`
}

// OrgAgentAsked is the answer to an ask: the chat in the caller's space the
// message went into (one per agent and place, made on the first ask), and the
// turn that answers it. The answer arrives in that chat.
type OrgAgentAsked struct {
	Workstream string   `json:"workstream"`
	Chat       string   `json:"chat"`
	Turn       string   `json:"turn"`
	Agent      AgentRef `json:"agent"`
}
