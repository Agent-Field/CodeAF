package api

import "time"

// FactorySetup carries first-run progress from the engine, including unfinished reads after restart.
type FactorySetup struct {
	ID     string      `json:"id"`
	State  string      `json:"state" jsonschema:"enum=github,enum=repos,enum=reading,enum=checkouts,enum=done"`
	Mode   string      `json:"mode" jsonschema:"enum=solo,enum=team"`
	Server string      `json:"server,omitempty"`
	GitHub SetupGitHub `json:"github"`
	Repos  []SetupRepo `json:"repos"`
}
type SetupGitHub struct {
	// The connected credential's verified GitHub profile, distinct from the optional gh CLI account.
	Handle       string   `json:"handle,omitempty"`
	Name         string   `json:"name,omitempty"`
	AvatarURL    string   `json:"avatar_url,omitempty"`
	GH           *SetupGH `json:"gh"`
	Organization string   `json:"organization"`
	VisibleRepos int      `json:"visible_repos"`
	Connected    bool     `json:"connected"`
	Error        *string  `json:"error"`
}
type SetupGH struct {
	Login string `json:"login"`
	Path  string `json:"path"`
}
type SetupRepo struct {
	ID         string `json:"id"`
	FullName   string `json:"full_name"`
	OpenIssues int    `json:"open_issues"`
	// OpenIssuesExact is true when OpenIssues counts issues alone. False is
	// GitHub's open_issues_count, issues and pull requests together, kept
	// when GraphQL did not count the repository.
	OpenIssuesExact   bool       `json:"open_issues_exact"`
	Pipeline          *string    `json:"pipeline" jsonschema:"enum=file,enum=defaults"`
	Archived          bool       `json:"archived"`
	Selected          bool       `json:"selected"`
	Checkout          *string    `json:"checkout"`
	SuggestedCheckout string     `json:"suggested_checkout"`
	CloneMB           int        `json:"clone_mb"`
	Read              string     `json:"read" jsonschema:"enum=next,enum=reading,enum=done,enum=empty,enum=waiting,enum=rate_limited,enum=skipped"`
	ReadCount         int        `json:"read_count"`
	WaitingS          int        `json:"waiting_s"`
	ResumesAt         *time.Time `json:"resumes_at"`
	Clone             string     `json:"clone" jsonschema:"enum=missing,enum=cloning,enum=found,enum=skipped,enum=failed"`
	CloneError        *string    `json:"clone_error"`
}
type FactorySetupRequest struct {
	ID      string   `json:"id,omitempty"`
	Verb    string   `json:"verb" jsonschema:"enum=discover,enum=scope,enum=ingest,enum=retry,enum=connect,enum=select_repos,enum=retry_read,enum=clone,enum=checkout,enum=skip,enum=back,enum=done,enum=continue"`
	Source  string   `json:"source,omitempty" jsonschema:"enum=gh,enum=token"`
	Token   string   `json:"token,omitempty"`
	RepoIDs []string `json:"repo_ids,omitempty"`
	RepoID  string   `json:"repo_id,omitempty"`
	Path    string   `json:"path,omitempty"`
}

// FactoryAccess reports a link's validity separately from the caller's GitHub sign-in.
type FactoryAccess struct {
	// AccessToken is a completed native session grant; the app host consumes it before replying.
	AccessToken string `json:"access_token,omitempty"`
	// DeviceToken is a password sign-up's or reset's trusted-device secret
	// (PasswordSignedIn.DeviceToken); the app host keeps it, never shows it.
	DeviceToken string        `json:"device_token,omitempty"`
	State       string        `json:"state" jsonschema:"enum=ready,enum=waiting,enum=joined,enum=expired,enum=revoked,enum=used_up,enum=no_access,enum=unreachable,enum=already_joined"`
	Factory     AccessFactory `json:"factory"`
	Link        string        `json:"link"`
	Detail      string        `json:"detail"`
	Message     string        `json:"message,omitempty"`
	Help        string        `json:"help,omitempty"`
	SignInURL   string        `json:"sign_in_url,omitempty"`
	UserCode    string        `json:"user_code,omitempty"`
	// MaxUses, Used and Remaining count the link's people; ExpiresAt is when
	// it stops admitting them, and EndedAt when a revoked, expired or used-up
	// link did. All stay empty for a link the factory did not recognise.
	MaxUses   int        `json:"max_uses,omitempty"`
	Used      int        `json:"used,omitempty"`
	Remaining int        `json:"remaining,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	// Kind is "reset" for an operator's password reset link; empty for an
	// invitation or an operator claim. Reason names the rule a refused
	// sign_up or reset broke (username_taken, username_invalid,
	// password_short, password_long, password_common,
	// password_contains_username, name_invalid); Message says it in words.
	Kind   string `json:"kind,omitempty"`
	Reason string `json:"reason,omitempty"`
}
type AccessFactory struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	Operator string `json:"operator"`
	// OperatorName and OperatorAvatarURL are that handle's GitHub profile as
	// recorded when they signed in; absent when no sign-in has recorded one.
	OperatorName      string   `json:"operator_name,omitempty"`
	OperatorAvatarURL string   `json:"operator_avatar_url,omitempty"`
	Repos             []string `json:"repos"`
	// SignIn is how a person may sign in here, most preferred first:
	// "password", "github". A server older than password accounts omits it,
	// which a client reads as GitHub only.
	SignIn []string `json:"sign_in,omitempty"`
	// InvitedName is the display name supplied by the sender of a ready invitation.
	InvitedName string `json:"invited_name,omitempty"`
	// PasswordPolicy describes the length and username checks for password sign-up.
	PasswordPolicy *PasswordPolicy `json:"password_policy,omitempty"`
	// ModelAccess says whose model access agents in this organization's
	// projects use: "organization" when its server runs them with the model
	// keys the operator set there, "member" when each runs on the driving
	// member's own engine and key. Only a link that matched carries it, and
	// never a character of a key. A server older than this field omits it.
	ModelAccess string `json:"model_access,omitempty" enum:"organization,member"`
	// ModelProviders names the providers this organization holds a model key
	// for (never a key or its last characters), so the invitee knows agents in
	// its projects run on the organization's model access. Only a link that
	// matched carries it; absent when the organization holds none.
	ModelProviders []string `json:"model_providers,omitempty"`
}

type PasswordPolicy struct {
	MinCharacters              int `json:"min_characters"`
	MaxBytes                   int `json:"max_bytes"`
	MinUsernameLettersOrDigits int `json:"min_username_letters_or_digits"`
}

// The values AccessFactory.ModelAccess may hold.
const (
	ModelAccessOrganization = "organization"
	ModelAccessMember       = "member"
)

type FactoryAccessRequest struct {
	Link string `json:"link"`
	// check only reads or polls; it never starts a sign-in. A factory advertises
	// support with access_check_post:true in GET /v1/about; older ones take only
	// sign_in and cancel and answer a check as GET with the link in the query.
	// decline ends a link made for one person, unused, for good; a factory
	// advertises it with access_decline:true in GET /v1/about.
	Verb string `json:"verb" jsonschema:"enum=sign_in,enum=cancel,enum=check,enum=sign_up,enum=reset,enum=decline"`
	// Username, Password and Name are sign_up's; Password alone is reset's.
	// The password is never logged, kept or answered.
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Name     string `json:"name,omitempty"`
	// WantDevice asks sign_up and reset for a device token
	// (PasswordSignIn.WantDevice).
	WantDevice bool `json:"want_device,omitempty"`
}

// FactoryDay counts visible jobs once per calendar day; unknown waiting time is null.
type FactoryDay struct {
	ID                   string   `json:"id"`
	Host                 string   `json:"host,omitempty"`
	Started              int      `json:"started"`
	Posted               int      `json:"posted"`
	Merged               int      `json:"merged"`
	WaitingMedianSeconds *float64 `json:"waiting_median_seconds"`
}

// JobDisplay is a binary-owned presentation rule, evaluated against the host clock.
type JobDisplay struct {
	RunningVisible bool `json:"running_visible"`
}

// SpendByRepo is GET /v1/spend/repos: what each repository's jobs spent over
// a range of the factory's own calendar days, from and to inclusive, for the
// repositories the caller can read. A JOB'S WHOLE SPEND IS PLACED ON ONE DAY:
// the day its run started, or, for a job that never ran, the day it was
// created (its chat's spend). The job document keeps one running figure, not
// spend by day, so a run that crosses midnight or a month counts entirely on
// its start day. A job that runs again starts its spend from nothing, so an
// earlier run's spend is not counted. Only jobs that spent something are
// counted, and only jobs with an owner/name repository or, in Personal, a
// folder on this computer, which is named by its last part and never by its
// path. Repos is sorted by
// name and is [] when nothing was spent; total_usd is their sum, plus
// other_usd. In an organization the report is its administrators', and its
// total is the whole organization's: what jobs the reader may not see spent is
// counted in other_usd over other_jobs jobs, with no repository named. Both
// are absent when the reader sees every job, and always in Personal.
type SpendByRepo struct {
	From string `json:"from"`
	To   string `json:"to"`
	// TimeZone is the IANA name of the zone the days are read in, such as
	// "Europe/London". It is absent when the factory cannot name its zone.
	TimeZone  string      `json:"time_zone,omitempty"`
	Repos     []RepoSpend `json:"repos"`
	OtherUSD  float64     `json:"other_usd,omitempty"`
	OtherJobs int         `json:"other_jobs,omitempty"`
	TotalUSD  float64     `json:"total_usd"`
}

// RepoSpend is one repository's line: dollars spent and how many jobs spent it.
type RepoSpend struct {
	Repo     string  `json:"repo"`
	SpentUSD float64 `json:"spent_usd"`
	Jobs     int     `json:"jobs"`
}

// SpendByModel is GET /v1/spend/models: the same jobs and the same days as
// [SpendByRepo], split by the model recorded on each priced call. A dollar
// with no recorded model is unknown_usd, never guessed and never dropped.
// Models is dearest first, then by name, and is [] when nothing was spent
// on a named model. The sum of cost_usd and unknown_usd is [SpendByRepo]'s
// total_usd for the same days. Factory AI that is not booked on a job
// (a triage read, a scout, a page AI call that only reached the session
// ledger) is in neither figure.
type SpendByModel struct {
	From       string       `json:"from"`
	To         string       `json:"to"`
	TimeZone   string       `json:"time_zone,omitempty"`
	Models     []ModelSpend `json:"models"`
	UnknownUSD float64      `json:"unknown_usd,omitempty"`
}

// ModelSpend is one model's line over the range.
type ModelSpend struct {
	Model        string  `json:"model"`
	CostUSD      float64 `json:"cost_usd"`
	Calls        int     `json:"calls"`
	InputTokens  int64   `json:"input_tokens,omitempty"`
	OutputTokens int64   `json:"output_tokens,omitempty"`
	Jobs         int     `json:"jobs"`
}
