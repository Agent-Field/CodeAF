package api

// The job's doors to GitHub on the organization's server: the git door
// ([FactoryGitPath]) and the GitHub API door ([FactoryGitHubPath]). Each call
// goes to GitHub with the GitHub access of the member who started the job,
// and each is recorded where admins and that member can read it
// ([FactoryGitAuditPath]).

import "time"

// FactoryCloneWait bounds one clone a runner makes, directly or through a
// job's git door: a large repository takes minutes, and a clone that never
// ends must still fail its round.
const FactoryCloneWait = 15 * time.Minute

const (
	// FactoryGitHubPath is a job's GitHub API door:
	// {job}/user and {job}/repos/{owner}/{repo}[/…] for the job's own
	// repository, with the server runner's service access or the job's own
	// access (cfj_…) as the Basic password or bearer.
	FactoryGitHubPath = "/v1/factory/github/"
	// FactoryGitAuditPath reads the doors' records: every one for an admin,
	// a member's own jobs' for that member; ?job=N narrows it to one job.
	FactoryGitAuditPath = "/v1/factory/git-audit"

	// The door a call went through.
	FactoryDoorGit = "git"
	FactoryDoorAPI = "api"
)

// FactoryGitCall is one call through a job's door.
type FactoryGitCall struct {
	At        string `json:"at"`
	Job       int    `json:"job"`
	StartedBy string `json:"started_by,omitempty"`
	Repo      string `json:"repo"`
	// Door is git or api.
	Door   string `json:"door"`
	Method string `json:"method"`
	// Class is what kind of call it was, never its full address: fetch or
	// push for git; the API path's shape for the API door
	// (pulls/:n/comments, user).
	Class  string `json:"class"`
	Status int    `json:"status"`
	// By is who called: the runner, or the job's own access (job).
	By string `json:"by"`
}

// FactoryGitCalls answers [FactoryGitAuditPath], oldest first.
type FactoryGitCalls struct {
	Calls []FactoryGitCall `json:"calls"`
}

// FactoryGitAccess is what a step's reasoner is handed in its git_access
// input field when it declares one: where its git and GitHub API calls go
// for the job, and the job's own access to open them with. It holds no
// GitHub token, and the access ends with the job's grant.
type FactoryGitAccess struct {
	// GitURL replaces https://github.com/ in the job's clone and remote
	// URLs: {server}/v1/factory/git/{job}/github.com/.
	GitURL string `json:"git_url"`
	// APIURL replaces https://api.github.com:
	// {server}/v1/factory/github/{job}.
	APIURL   string `json:"api_url"`
	Username string `json:"username"`
	// Password is the job's own access (cfj_…), sent as the Basic password
	// to GitURL and as the bearer to APIURL.
	Password string `json:"password"`
	Repo     string `json:"repo"`
	// AuthorName and AuthorEmail are who the job's commits are by: the
	// job's person, the same identity the job's own steps commit under.
	// A node that commits for the job commits as them, not as its image's
	// default Git configuration. They are empty only for a job with no
	// person, and the fallback is codeaf, as for the job's own steps.
	AuthorName  string `json:"author_name,omitempty"`
	AuthorEmail string `json:"author_email,omitempty"`
}
