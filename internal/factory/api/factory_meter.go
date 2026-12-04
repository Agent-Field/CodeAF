package api

// The Factory's model door: the organization server's address that Factory
// services (the runner, SWE-AF, PR-AF) reach their model through, the job
// grants the runner registers with it, and the Factory spend reads. Factory
// spend is kept in a ledger of its own and never in the chat spend.
// docs/design/factory-metering-wire.md is the wire note for the app.

const (
	// FactoryModelPath is the base URL a Factory service is given in place of
	// its provider's: an OpenAI-style client appends /chat/completions.
	FactoryModelPath = "/v1/factory/model"
	// FactoryModelAccessPath is where the runner registers a job's grant
	// (POST), reads it (GET /{job}) and ends it (DELETE /{job}).
	FactoryModelAccessPath = "/v1/factory/model-access"
	// FactoryCapCheckPath is where the runner asks (POST [FactoryCapCheck])
	// whether the repo, team and organization caps now leave room for a
	// refused quote, before a yes at a cap runs the step again.
	FactoryCapCheckPath = FactoryModelAccessPath + "/check"
	// FactoryGitPath is the organization's server runner's git door:
	// {job}/{host}/{owner}/{repo}.git/… with the runner's service access as
	// the Basic password. The server calls the git host with the GitHub
	// access of the member who started the job the runner holds, never a
	// shared token.
	FactoryGitPath = "/v1/factory/git/"
	// FactorySpendPath is the read side: ?by=…&window=…, /jobs/{job}, /top.
	FactorySpendPath = "/v1/factory/spend"

	FactoryGrantOpen   = "open"
	FactoryGrantCapped = "capped"

	// The limits a Factory call can be stopped at.
	FactoryLimitJob  = "job"
	FactoryLimitRepo = "repo"
	FactoryLimitTeam = "team"
	FactoryLimitOrg  = "org"

	FactoryWindowMonth = "month"
	FactoryWindow30d   = "30d"
)

// FactoryModelGrant is what the runner registers for one job's step before it
// dispatches it: who and what the job's model calls are for, and its budget.
type FactoryModelGrant struct {
	Job  int    `json:"job"`
	Step string `json:"step,omitempty"`
	// Role is worker, planner or checker; empty is worker.
	Role string `json:"role,omitempty"`
	Repo string `json:"repo,omitempty"`
	// StartedBy is the handle of the person who started the job.
	StartedBy string `json:"started_by,omitempty"`
	Team      string `json:"team,omitempty"`
	// Services are the Factory services (swe-af, pr-af) the step is sent to,
	// whose calls are attributed to this job while the grant is live.
	Services []string `json:"services,omitempty"`
	// BudgetUSD is the job's whole budget; zero uses the organization's
	// default job budget, if it set one.
	BudgetUSD float64 `json:"budget_usd,omitempty"`
}

// FactoryModelAccess is a grant's answer: the job's own model access.
type FactoryModelAccess struct {
	Job      int    `json:"job"`
	ModelURL string `json:"model_url"`
	Token    string `json:"token"`
	// GitToken is the job's own git access (cfg_…): it opens the job's git
	// and GitHub API doors ([FactoryGitPath], [FactoryGitHubPath]) while the
	// server runner holds the job, and no model call. Token opens no door.
	GitToken  string  `json:"git_token,omitempty"`
	ExpiresAt string  `json:"expires_at"`
	BudgetUSD float64 `json:"budget_usd,omitempty"`
}

// FactoryModelGrantState is whether a job's model access is still open, and
// when it is capped, the sentence that says which limit and what to do.
type FactoryModelGrantState struct {
	Job      int     `json:"job"`
	State    string  `json:"state"`
	Words    string  `json:"words,omitempty"`
	Limit    string  `json:"limit,omitempty"`
	SpentUSD float64 `json:"spent_usd"`
	// NodeSpentUSD is the part of SpentUSD the reasoner nodes (every service
	// but the runner) spent: what the runner copies into the job's own books,
	// which already hold the runner's own calls.
	NodeSpentUSD float64 `json:"node_spent_usd"`
	// QuoteUSD is the quote of the call the door refused when it capped the
	// grant; absent when a billed call used the last of a limit.
	QuoteUSD  float64 `json:"quote_usd,omitempty"`
	BudgetUSD float64 `json:"budget_usd,omitempty"`
}

// FactoryCapCheck asks whether the repo, team and organization monthly caps
// that count a job's grant leave room for a quote. The answer is a
// [FactoryModelGrantState]: open, or capped with the cap still in the way.
// The job's own budget is not part of it.
type FactoryCapCheck struct {
	Grant    FactoryModelGrant `json:"grant"`
	QuoteUSD float64           `json:"quote_usd"`
}

// FactorySpendRow is one group's Factory spend in a window. By repository, a
// row with an empty Key is the spend of the repositories the reader is not
// named: those a named administrator could not open, or jobs with none.
type FactorySpendRow struct {
	Key       string  `json:"key"`
	USD       float64 `json:"usd"`
	QuoteUSD  float64 `json:"quote_usd"`
	Calls     int     `json:"calls"`
	OverQuote int     `json:"over_quote"`
}

// FactorySpend is GET /v1/factory/spend.
type FactorySpend struct {
	By     string            `json:"by"`
	Window string            `json:"window"`
	Since  string            `json:"since"`
	Scope  string            `json:"scope"`
	USD    float64           `json:"usd"`
	Rows   []FactorySpendRow `json:"rows"`
}

// FactoryCall is one metered call on a job's page.
type FactoryCall struct {
	At           string  `json:"at"`
	Step         string  `json:"step,omitempty"`
	Role         string  `json:"role,omitempty"`
	Model        string  `json:"model"`
	Service      string  `json:"service,omitempty"`
	TokensIn     int     `json:"tokens_in"`
	TokensOut    int     `json:"tokens_out"`
	Cached       int     `json:"cached,omitempty"`
	QuoteUSD     float64 `json:"quote_usd"`
	USD          float64 `json:"usd"`
	OverQuote    bool    `json:"over_quote,omitempty"`
	GenerationID string  `json:"generation_id,omitempty"`
}

// FactoryJobSpend is GET /v1/factory/spend/jobs/{job}: one job's quote
// against what the provider billed, call by call. Repo is absent when the
// reader, a named administrator, could not open the job's repository.
type FactoryJobSpend struct {
	Job       int           `json:"job"`
	Repo      string        `json:"repo,omitempty"`
	StartedBy string        `json:"started_by,omitempty"`
	Team      string        `json:"team,omitempty"`
	USD       float64       `json:"usd"`
	QuoteUSD  float64       `json:"quote_usd"`
	OverQuote int           `json:"over_quote"`
	Calls     []FactoryCall `json:"calls"`
}

// FactoryTopSpend is GET /v1/factory/spend/top: the biggest spenders.
type FactoryTopSpend struct {
	Window string            `json:"window"`
	Since  string            `json:"since"`
	Scope  string            `json:"scope"`
	Jobs   []FactorySpendRow `json:"jobs"`
	Repos  []FactorySpendRow `json:"repos"`
	People []FactorySpendRow `json:"people"`
	Teams  []FactorySpendRow `json:"teams"`
}
