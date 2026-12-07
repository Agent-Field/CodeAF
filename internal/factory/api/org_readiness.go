package api

// OrgReadiness is GET /v1/org/readiness: what an organization's server has
// in place for its factory to run, read by the operator before a factory is
// attached. Each part is a fact the server keeps; one it cannot know is
// absent rather than read as missing.
type OrgReadiness struct {
	// GitHub is who the server reaches GitHub as. Absent on a server with no
	// GitHub link at all; {connected: false} when no token resolves.
	GitHub *OrgGitHub `json:"github,omitempty"`
	// KeyProviders are the model providers the organization keeps a key for
	// (GET /v1/org/keys), which its agents call models with; [] is none.
	KeyProviders []string `json:"key_providers"`
	// AgentRunner is where the organization's agents run: "server" or
	// "driver" (a person's own computer), as the operator's choice resolves.
	AgentRunner string `json:"agent_runner"`
	// Runners counts the computers enrolled on the server; absent on a
	// server that keeps no runners.
	Runners *OrgRunners `json:"runners,omitempty"`
}

// OrgGitHub is the server's GitHub link: connected when a token resolves,
// the login it acts as, and how it found the token (gh, token or env).
type OrgGitHub struct {
	Connected bool   `json:"connected"`
	Login     string `json:"login,omitempty"`
	Via       string `json:"via,omitempty"`
}

// OrgRunners is the enrolled computers: every one that ever registered
// (by machine), the ones online now and ready, and the ones online that need
// a model provider set up before they can run.
type OrgRunners struct {
	Enrolled     int `json:"enrolled"`
	Online       int `json:"online"`
	NeedProvider int `json:"need_provider"`
}
