package api

// FeatureOrgScope advertises GET /v1/org/scope ([OrgScope]).
const FeatureOrgScope = "org_scope"

// OrgScope is GET /v1/org/scope: what any signed-in person may know about
// the organization's server before they ask its agents anything. It names the
// model the server's agents answer on and who pays for it, what those agents
// can reach, and whether the server keeps a person's own keys. It never
// carries a key, a key's tail or who set one: those stay on the operator's
// GET /v1/org/keys. Each part the server cannot say for certain is absent
// rather than guessed.
type OrgScope struct {
	// Operator is whether the caller is the organization's operator.
	Operator bool `json:"operator"`
	// Model is what the server's agents answer an ordinary message on.
	Model OrgScopeModel `json:"model"`
	// Reach is what the organization's agents can reach.
	Reach OrgScopeReach `json:"reach"`
	// PersonalKeys says whether a person may keep their own model key or
	// GitHub token on this server (GET/PUT/DELETE /v1/hosted/keys).
	PersonalKeys OrgScopeKeys `json:"personal_keys"`
}

// OrgScopeModel is the server's model. Model and Effort are absent on a
// server that runs no agents of its own.
type OrgScopeModel struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Runner is where the organization's agents run: "server" or "driver".
	Runner string `json:"runner"`
	// Provider is the provider the organization's model key is for.
	Provider string `json:"provider"`
	// Payer is whose key pays: "org" when the organization keeps a key for
	// Provider, "none" when it keeps none.
	Payer string `json:"payer"`
}

// The payers [OrgScopeModel.Payer] names.
const (
	OrgScopePayerOrg  = "org"
	OrgScopePayerNone = "none"
)

// OrgScopeReach is what the organization's agents can reach.
type OrgScopeReach struct {
	// GitHub is the server's GitHub link; absent on a server with none. Its
	// Login is named to the operator only.
	GitHub *OrgGitHub `json:"github,omitempty"`
	// Repositories counts the repositories the server watches.
	Repositories int `json:"repositories"`
	// GitHosts are the origins a hosted chat's git may reach; absent when
	// hosted chats are off.
	GitHosts []string `json:"git_hosts,omitempty"`
}

// OrgScopeKeys is whether the server keeps a person's own keys, and for
// which providers.
type OrgScopeKeys struct {
	Served    bool     `json:"served"`
	Providers []string `json:"providers"`
}
