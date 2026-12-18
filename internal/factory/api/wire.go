// Package api is the factory's wire: the JSON shapes `/v1` speaks, the codec
// between them and the Go floor ([factory.Snapshot], [factory.Item]), and the
// names of the verbs the server answers.
//
// THE CODEC IS THE ONE PLACE THE TWO VOCABULARIES MEET. The API and the
// dashboard say job, step, pipeline and backlog; the Go internals still say
// item, stage, recipe and new (docs/design/factory/ARCHITECTURE.md §2). No
// other package maps one onto the other, so a word changes in one file.
//
// A Job carries two kinds of field. The product fields are what the dashboard
// draws. The desk fields, marked `desk` in their comments, are what the TUI
// page reads and the dashboard does not: the TUI is a client of the same API,
// and a field it draws that the wire dropped would be a blank on the desk that
// nobody notices until a person does. Fields the Go floor cannot supply yet are
// `omitempty` and say so in one line.
package api

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/live"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// Contract is the wire contract version `GET /v1/me` and `GET /v1/about` report. Bump it only for
// a breaking wire change (a field removed, renamed or re-typed, a verb's
// meaning changed); additive fields never bump it.
const Contract = 2

// Factory names the server every response comes from.
type Factory struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Version string `json:"version"`
}

// ReasonNoVisibleRepos is Queue.Reason when a signed-in GitHub viewer can
// read none of this factory's repositories. The HTTP status stays 200.
const ReasonNoVisibleRepos = "no_visible_repos"

// ReasonHasWork is the reason on Drop's 409 when the job's local branch or
// folder holds work a drop would delete; the error names it. The same drop
// with `"discard": true` is the person's yes to deleting it.
const ReasonHasWork = "has_work"

// ReasonHasRunning is the reason on the 409 that refuses to turn a repository
// off (`PUT /v1/repos/{owner}/{repo}` or `PUT /v1/repos`) while any of its
// jobs is running, queued or waiting on a person; the error names them. The
// same write with `"stop": true` is the person's yes to stopping them first.
// It is also the reason when one of those stops failed: the repository is
// still on, and the error names the job.
const ReasonHasRunning = "has_running"

// ReasonRepoOff is the reason on the 409 that refuses a door that would work
// on a job of a repository that is off; the error is
// [factory.RepoOffWords].
const ReasonRepoOff = "repo_off"

// ReasonInFlight is the reason on the 409 that refuses a comment on a job's
// issue while another comment on the same job is still being posted, so a
// double click posts once. Nothing was posted by the refused call.
const ReasonInFlight = "in_flight"

// The outcome on a failure of a job's issue comment
// (POST /v1/jobs/{id}/issue_comment): refused says nothing was posted;
// unknown says GitHub's answer cannot say, so the person reads the issue
// before posting again. A factory older than the field sends none.
const (
	CommentRefused = "refused"
	CommentUnknown = "unknown"
)

// ReasonNeedsCheckout is the reason on the 409 that refuses a start whose
// repository has no checkout on the factory's machine and cannot be cloned
// there; the error is [factory.NeedsCheckout]'s sentence, naming why. It is
// answered before anything is written, so the job's version has not moved.
const ReasonNeedsCheckout = "needs_checkout"

// ReasonGitHubAccess is the reason on the 409 that refuses a member's read of
// a repository on the organization's server because the member has no GitHub
// access there: the error is [factory.NeedsGitHubAccess]'s sentence ("Add
// your GitHub access to start jobs on owner/name."). The server never reads
// for a member through a connection of its own.
const ReasonGitHubAccess = "github_access"

// QueueReadMaxBytes is the Desk transport limit for a full queue frame.
const QueueReadMaxBytes = 8 << 20

// Queue is `GET /v1/queue`: the whole floor as one person sees it.
type Queue struct {
	// WeekJobSpend is the whole floor's stored job spend placed in the
	// current calendar week. It is absent from narrower views.
	WeekJobSpend *WeekJobSpend `json:"week_job_spend,omitempty"`

	// PipelinePerformance summarizes readable latest runs with a saved
	// pipeline name and complete start/end timestamps, before queue search.
	PipelinePerformance []PipelinePerformance `json:"pipeline_performance,omitempty"`
	// PipelinePerformanceTruncated marks omitted pipeline rows or step counts.
	PipelinePerformanceTruncated bool `json:"pipeline_performance_truncated,omitempty"`
	// HasRecordedRuns is positive evidence of one or more readable saved runs.
	// Missing evidence gives no lifetime answer, since job runs can be cleared.
	HasRecordedRuns bool `json:"has_recorded_runs,omitempty"`
	// SetupClaim is the saved team operator claim, available to whole-floor viewers.
	SetupClaim *FactorySetupClaim `json:"setup_claim,omitempty"`
	// FirstRunAt and FirstRunJob are the earliest job run the factory
	// keeps in its run history, and NeverRun says for certain that it has
	// never started a job; all three for whole-floor viewers only.
	FirstRunAt  *time.Time `json:"first_run_at,omitempty"`
	FirstRunJob int        `json:"first_run_job,omitempty"`
	NeverRun    bool       `json:"never_run,omitempty"`

	Mode     string                           `json:"mode,omitempty"`
	People   map[string]factory.PersonSummary `json:"people"`
	Factory  Factory                          `json:"factory"`
	Since    Since                            `json:"since"`
	Jobs     []Job                            `json:"jobs"`
	Repos    []Repo                           `json:"repos"`
	Strip    []Cell                           `json:"strip"`
	Capacity Capacity                         `json:"capacity"`
	Me       string                           `json:"me"`
	Desk     *QueueDesk                       `json:"desk,omitempty"`
	NeedsYou []NeedsYouGroup                  `json:"needs_you,omitempty"`
	// Forecast is what the floor will likely ask next, labelled as an
	// estimate ([QueueForecast]); absent when nothing can be reckoned.
	Forecast *QueueForecast `json:"forecast,omitempty"`
	// Reason is set only for a signed-in viewer who can see no repository.
	Reason string `json:"reason,omitempty"`
	// Model is the model a job's steps run on when it names none: the
	// default of the machine running them, absent when this factory does not
	// know it (a runner elsewhere decides).
	Model string `json:"model,omitempty"`
	// GitHub is `not_connected` on a factory on the person's own machine
	// whose computer has no GitHub connection: its runner runs folder jobs and
	// repositories it already has a checkout of, but no issue is read and a
	// repository with no checkout cannot be cloned until GitHub is connected.
	// Absent when GitHub is connected, on a team server, or when the factory
	// cannot tell.
	GitHub string `json:"github,omitempty" jsonschema:"enum=not_connected"`
}

// FactorySetupClaim is the team operator identity recorded during setup.
type FactorySetupClaim struct {
	Login     string    `json:"login"`
	ClaimedAt time.Time `json:"claimed_at"`
}

// WeekJobSpend covers Monday through the current day in the factory's zone.
// Placement follows [factory.SpentIn]; spend outside jobs has no row here.
type WeekJobSpend struct {
	From     string  `json:"from"`
	To       string  `json:"to"`
	TotalUSD float64 `json:"total_usd"`
}

// PipelinePerformance groups latest finished runs by repository and saved
// pipeline name. Runs is the denominator for duration, spend and stop rates.
// StopsByStep counts runs with a saved terminal failure at the named step.
type PipelinePerformance struct {
	Repo             string         `json:"repo,omitempty"`
	Pipeline         string         `json:"pipeline"`
	Runs             int            `json:"runs"`
	DurationMS       int64          `json:"duration_ms"`
	SpentUSD         float64        `json:"spent_usd"`
	MedianDurationMS float64        `json:"median_duration_ms"`
	MedianSpentUSD   float64        `json:"median_spent_usd"`
	StopsByStep      map[string]int `json:"stops_by_step,omitempty"`
	// Merged counts runs in the sample whose pull request merged. Proved
	// counts runs whose proof step finished done with a recorded start, and
	// MedianProofMS is the median of that step's last round, start to end,
	// over those runs; absent when none did. An older factory sends neither
	// count.
	Merged        int     `json:"merged"`
	Proved        int     `json:"proved"`
	MedianProofMS float64 `json:"median_proof_ms,omitempty"`
}

// GitHubNotConnected is [Queue.GitHub]'s one value.
const GitHubNotConnected = "not_connected"

// QueueDesk is what the TUI page reads off the floor that the dashboard does
// not draw. It is one block so a reader of the wire sees at a glance which
// fields are the desk's.
type QueueDesk struct {
	Now          time.Time      `json:"now"`
	Sources      []Source       `json:"sources"`
	Busy         map[int]string `json:"busy,omitempty"`
	BusyAll      string         `json:"busy_all,omitempty"`
	LastReadCost float64        `json:"last_read_cost,omitempty"`
	// ScoutPrice is what one Look closer typically costs, for its button.
	ScoutPrice float64 `json:"scout_price,omitempty"`
	Marked     []int   `json:"marked,omitempty"`
	// Checkouts has no omitempty ON PURPOSE: null is a seam that does not
	// say, and {} is a seam that knows no checkout ([factory.Snapshot]).
	Checkouts map[string]string `json:"checkouts"`
	// Estimates is how good the measured ranges are: how many finished jobs
	// the factory can see, and how many backtested ones spent inside their
	// range ("8 of 10 inside the range").
	Estimates *Calibration `json:"estimates,omitempty"`
}

// Estimate is one job's measured range (desk): dollars and minutes from the
// 10th to the 90th percentile of N similar finished jobs, in Repo (absent:
// every repository). Widened says misses widened it. Basis is "read" when
// the jobs were matched on the job's read, or "kind" when they are the latest
// finished jobs of the same kind, read or not ("from 12 jobs in api, not
// read").
type Estimate struct {
	USDLo   float64 `json:"usd_lo"`
	USDHi   float64 `json:"usd_hi"`
	MinLo   int     `json:"min_lo"`
	MinHi   int     `json:"min_hi"`
	N       int     `json:"n"`
	Repo    string  `json:"repo,omitempty"`
	Widened bool    `json:"widened,omitempty"`
	Basis   string  `json:"basis,omitempty"`
	// Left is a running job's likely spend from here to its end, from the
	// similar finished jobs that spent at least what it has so far; absent
	// below five such jobs. A running job with Left but no whole figure has
	// n 0 and no usd_lo or usd_hi to read.
	Left *Left `json:"left,omitempty"`
}

// NewEstimate is GET /v1/repos/{owner}/{repo}/estimate?kind=K's answer:
// what a job of that kind in that repository is likely to cost before it
// exists, from the latest finished jobs of the kind (basis "kind"). Estimate
// is absent while fewer than five such jobs finished.
type NewEstimate struct {
	Factory  Factory   `json:"factory"`
	Repo     string    `json:"repo"`
	Kind     string    `json:"kind"`
	Estimate *Estimate `json:"estimate,omitempty"`
}

// Left is what a running job will likely spend from now (desk).
type Left struct {
	USDLo float64 `json:"usd_lo"`
	USDHi float64 `json:"usd_hi"`
	N     int     `json:"n"`
}

// Calibration is the measured ranges' record (desk): Jobs finished jobs
// seen, Hit of Of backtested ones inside their range, and the same per basis
// ("read", "kind"), so a job's range shows the record of its own basis.
type Calibration struct {
	Jobs  int                `json:"jobs"`
	Hit   int                `json:"hit"`
	Of    int                `json:"of"`
	Basis map[string]HitRate `json:"basis,omitempty"`
}

// HitRate is Hit of Of backtested ranges inside (desk).
type HitRate struct {
	Hit int `json:"hit"`
	Of  int `json:"of"`
}

// Since is the handover: what happened since the person last looked.
// SpentToday is the runner's figure for the calendar day, which is not Spent:
// Spent counts only what began during this shift.
type Since struct {
	At          time.Time `json:"at"`
	Shipped     int       `json:"shipped"`
	Arrived     int       `json:"arrived"`
	Asked       int       `json:"asked"`
	Handled     int       `json:"handled"`
	Spent       float64   `json:"spent"`
	SpentToday  float64   `json:"spent_today"`
	MergedToday int       `json:"merged_today"`
	MergedWeek  int       `json:"merged_week"`
	Hours       [24]int   `json:"hours"`
	Shipping    []string  `json:"shipping,omitempty"`
}

// Cell is one chip of the pipeline strip: a step with jobs in it, and whether
// an approve waits there.
type Cell struct {
	Label   string `json:"label,omitempty"`
	Step    string `json:"step"`
	Jobs    int    `json:"jobs"`
	Waiting bool   `json:"waiting,omitempty"`
}

// Capacity is how much the floor may run and spend.
type Capacity struct {
	Benches int     `json:"benches"`
	Daily   float64 `json:"daily"`
	Rail    float64 `json:"rail"`
	Queued  int     `json:"queued"`
	// MachinesOnline counts machines heard inside the offline window, busy
	// or idle, every handle. Busy counts those holding a job. Both are
	// counts, so zero is sent: an absent field would be an older factory.
	MachinesOnline int `json:"machines_online"`
	Busy           int `json:"busy"`
	// Workers remains for an older reader. Presence is machines_online and
	// busy; this list is not filled.
	Workers []Worker `json:"workers,omitempty"`
}

// Source is a connected source of jobs (desk). The github row is ALSO HOW A
// CLIENT SAYS WHEN GITHUB WAS LAST READ: it is here only while a poll on the
// factory's machine is alive (it tried within the factory's FactsFresh window,
// internal/factory/github), and absent when nothing is polling, which reads
// as GitHub not being checked at all.
type Source struct {
	Name   string   `json:"name"`
	Writes bool     `json:"writes,omitempty"`
	Repos  []string `json:"repos,omitempty"`
	// Polled is when the poll last read this source WITHOUT A FAILURE, the
	// time a "checked 2 min ago" says. It is absent until a read has gone
	// well: never a zero time.
	Polled time.Time `json:"polled,omitzero"`
	// Tried is when the most recent completed poll was attempted.
	Tried time.Time `json:"tried,omitzero"`
	// Trouble is the last read's failure in a few words ("token refused",
	// "not reachable"); absent when the last read went well.
	Trouble string `json:"trouble,omitempty"`
	// Polling is a read in flight now: a "Check GitHub now" (factory.refresh)
	// shows here within a second, and it ends with the read: Polled moves, or
	// Trouble says why not.
	Polling bool   `json:"polling,omitempty"`
	Reading string `json:"reading,omitempty"`
	Read    int    `json:"read,omitempty"`
	Of      int    `json:"of,omitempty"`
	Items   int    `json:"items,omitempty"`
	// Reads are the newest completed reads, newest first: when, how many
	// entries were listed, how many were new jobs, and the trouble words of
	// a read that failed. Hello factory.source_reads.
	Reads []factory.SourceRead `json:"reads,omitempty"`
	// Week is this UTC week from Monday: reads completed, entries listed, jobs
	// filed and how many of those wait on a person now. Hello
	// factory.source_week.
	Week *factory.SourceWeek `json:"week,omitempty"`
}

// Repo is a repository the queue's jobs are on and the pipeline it runs. The
// queue lists only repositories that are on (a repository that is off takes
// its jobs out of the queue with it), so a listed repository's Watched is true
// unless the factory keeps no watched list at all, whose poll reads nothing.
// There is no separate on: listed is on.
type Repo struct {
	Name     string `json:"name"`
	Watched  bool   `json:"watched"`
	Checkout string `json:"checkout,omitempty"`
	// CheckedOut says the factory's machine knows a checkout of the
	// repository; false is none known, whose jobs are cloned on their first
	// step or refused (the job's own `checkout` says which).
	CheckedOut bool `json:"checked_out"`
	// CheckoutState is how a run of the repository gets its folder on the
	// factory's machine, in the words a job's own `checkout` says and from
	// the same door a start asks ([factory.CheckoutState]): `here`,
	// `will_clone` (the runner clones it on the first job's first step, the
	// normal state of a repository no job has run on yet) or `missing` (a
	// start is refused 409 needs_checkout). It names no path. Absent is a
	// factory that does not know its machine's checkouts (its runners keep
	// their own), never a guess.
	CheckoutState string    `json:"checkout_state,omitempty" jsonschema:"enum=here,enum=will_clone,enum=missing"`
	Pipeline      *Pipeline `json:"pipeline,omitempty"`
	Team          string    `json:"team,omitempty"`   // desk
	Areas         []string  `json:"areas,omitempty"`  // desk
	Habits        []string  `json:"habits,omitempty"` // desk
	Hue           int       `json:"hue,omitempty"`    // desk
	CIRed         bool      `json:"ci_red,omitempty"` // desk
	// Keeper is who keeps the repository on the factory: the operator who
	// last turned it on, and when. Absent on a repository turned on before
	// the factory kept it. Hello word `factory.repo_keeper`.
	Keeper *factory.RepoKeep `json:"keeper,omitempty"`
	// BranchPrefix is how every new job branch on the repository starts
	// ("fx/"), as the operator set it (PUT /v1/repos/{owner}/{repo}/branch-prefix).
	// Absent is the factory's default: the person's handle or factory/.
	// Feature repo_branch_prefix.
	BranchPrefix string `json:"branch_prefix,omitempty"`
	// NeedsWorkstream says the caller reads this repository only through the
	// organization, so a job on it is made in a workstream they can edit: the
	// desk's New job sheet offers a Workstream field for it (Factory film D22).
	// Absent for the operator, a GitHub member whose own sign-in reads it, and
	// a solo factory.
	NeedsWorkstream bool `json:"needs_workstream,omitempty"`
}

// Pipeline is a repository's steps in order, per kind of job, and the policy
// every proof must show (code: [factory.Recipe]). Text, Start, Size, Origin
// and Personal are the file the pipeline route read; a queue repository's
// pipeline leaves them empty because the floor's recipe does not carry them.
type Pipeline struct {
	DefaultBudget float64              `json:"default_budget"`
	Problems      []string             `json:"problems,omitempty"`
	Source        string               `json:"source,omitempty"` // file, markdown or defaults, from internal/factory/pipeline
	Steps         []StepDef            `json:"steps"`
	ByKind        map[string][]StepDef `json:"by_kind,omitempty"`
	Policy        []string             `json:"policy,omitempty"`
	Habits        []string             `json:"habits,omitempty"`
	Adapt         map[string]string    `json:"adapt,omitempty"`
	// Text is the repository file as it was read. PersonalText is
	// ~/.codeaf/factory.yaml when that file tightened the read.
	Text         string `json:"text,omitempty"`
	PersonalText string `json:"personal_text,omitempty"`
	Personal     bool   `json:"personal,omitempty"`
	// HouseRules are the factory's own rules this read added to the
	// repository's (factory.HouseRules); absent when it keeps none. Its lines
	// are also in Policy and Start, so a client can tell which are the
	// factory's.
	HouseRules *factory.HouseRules `json:"house_rules,omitempty"`
	Origin     string              `json:"origin,omitempty"` // main, working tree, defaults, factory copy
	Start      *StartBlock         `json:"start,omitempty"`
	Size       *SizeBlock          `json:"size,omitempty"`
	// Merge is the file's `merge:` settings; absent is auto-merge off and the
	// repository's own choice of method.
	Merge *MergeBlock `json:"merge,omitempty"`
	// Pipelines is every pipeline a job on this repository can run, from the
	// repository's file, the factory's copy of it, the factory's library and
	// the built-in steps, each once with where it came from: what "Pick the
	// pipeline" offers. Absent from a factory that predates the library.
	Pipelines []PipelineChoice `json:"pipelines,omitempty"`
	// StepStats is how each step did on this repository's jobs over the last
	// StepStatsDays days (pipeline read only); absent from an older factory.
	StepStats     []StepStat `json:"step_stats,omitempty"`
	StepStatsDays int        `json:"step_stats_days,omitempty"`
}

// StepStatsWindow is how far back a pipeline read's step stats look.
const StepStatsWindow = 30

// StepStat is one step's runs that ended in the window: done or failed, never
// skipped. Passed counts done, Failed counts failed, CostUSD sums what they
// spent and MedianMS is how long one round took at the median (absent when no
// run kept its start).
type StepStat struct {
	Step     string  `json:"step"`
	Runs     int     `json:"runs"`
	Passed   int     `json:"passed"`
	Failed   int     `json:"failed"`
	CostUSD  float64 `json:"cost_usd"`
	MedianMS int64   `json:"median_ms,omitempty"`
}

// MergeBlock is a pipeline's merge settings on the wire.
type MergeBlock struct {
	Auto   bool   `json:"auto,omitempty"`
	Method string `json:"method,omitempty"`
	// Rules are the file's named merge rules ([factory.MergeRule]), absent
	// when it names none ([FeatureMergeRules]).
	Rules []factory.MergeRule `json:"rules,omitempty"`
}

// StartBlock is the file's start: what may begin without a person.
type StartBlock struct {
	Labels   []string `json:"labels"`
	MaxSize  string   `json:"max_size"`
	MaxCost  float64  `json:"max_cost"`
	Never    []string `json:"never"`
	AskFirst []string `json:"ask_first"`
}

// SizeBlock is the file's size: how S, M and L are decided.
type SizeBlock struct {
	PRLines [2]int `json:"pr_lines"`
	Issue   string `json:"issue"`
}

// StepDef is one step as the pipeline defines it (code: [factory.Stage]).
type StepDef struct {
	Label string `json:"label,omitempty"`
	// Parent is the name of the step that called this one in an AgentField
	// run, absent for a top-level step; steps sharing a group ran at once.
	// Both are absent on every step a factory runs itself.
	Parent string `json:"parent,omitempty"`
	Group  string `json:"group,omitempty"`
	// GroupLabel is what the group this step ran at once with is called, in a
	// person's words ("Investigate"); absent when its members share no words.
	GroupLabel string `json:"group_label,omitempty"`
	// Target and Input are an agentfield step's reasoner ("<node>.<reasoner>")
	// and its input mapping; absent on every other step.
	Target string            `json:"target,omitempty"`
	Input  map[string]string `json:"input,omitempty"`
	Name   string            `json:"name"`
	Kind   string            `json:"kind,omitempty"`
	Ask    string            `json:"ask,omitempty"`
	Until  string            `json:"until,omitempty"`
	// UntilSentence is the file's until line before it is folded into the
	// runner's mechanical rule. The pipeline route sets it.
	UntilSentence string `json:"until_sentence,omitempty"`
	Max           int    `json:"max,omitempty"`
	Fixed         bool   `json:"fixed,omitempty"`
	Custom        bool   `json:"custom,omitempty"`
	Off           bool   `json:"off,omitempty"`
	When          string `json:"when,omitempty"`   // desk
	Effort        string `json:"effort,omitempty"` // desk
	// UseModel is the model the job's person picked for this step on this
	// job (factory.Stage.Model), absent for the job's own model. It is the
	// step's next run; Step.Model is the model it ran on.
	UseModel string `json:"use_model,omitempty"`
	// PipelineModel is the model the pipeline file pins for this step
	// (factory.Stage.PipelineModel), absent when it pins none. Only a
	// factory that pinned one sends it, so a worker echoes it back only to
	// a factory that knows it.
	PipelineModel string   `json:"pipeline_model,omitempty"`
	Fanout        string   `json:"fanout,omitempty"` // desk
	Proof         []string `json:"proof,omitempty"`  // desk
	Why           string   `json:"why,omitempty"`    // desk
	By            string   `json:"by,omitempty"`     // desk
	// Who is who an approve step waits on: absent for the job's person,
	// "@handle" for a named person, operator for any of the factory's
	// operators (factory.ApproverWord).
	Who string `json:"who,omitempty"`
	// WhoPaths are per-path approvers, [{path, who}]: the most specific path
	// the job's files touch names who the step waits on, with Who the default
	// (hello factory.approver_paths). Absent when the step names none.
	WhoPaths []factory.PathApprover `json:"who_paths,omitempty"`
	// Pass is who may pass an approve step: person, manager, or `manager when
	// <condition>` (factory.PassWord); absent when the pipeline does not say,
	// which reads as manager, or person on a fixed step.
	Pass string `json:"pass,omitempty"`
}

// Job states, as the API says them (ARCHITECTURE §2).
const (
	StateBacklog  = "backlog"
	StateQueued   = "queued"
	StateRunning  = "running"
	StateNeedsYou = "needs_you"
	StateDone     = "done"
	StateDropped  = "dropped"
)

// What Approve does on a job now ([Job.Gate]).
const (
	GatePlan = "plan"
	// GateStep is Manual's hold before a step: the step waits for the
	// person to go on. It is not a plan.
	GateStep     = "step"
	GateProof    = "proof"
	GateQuestion = "question"
	GateCap      = "cap"
)

// Step run states.
const (
	StepPending = "pending"
	StepRunning = "running"
	StepDone    = "done"
	StepFailed  = "failed"
	StepWaiting = "waiting"
	StepSkipped = "skipped"
)

// JobReadSize is a size a person did not label: the completed read's guess
// (From "read") or a pull request's measured lines (From "diff"). It is
// present only when the job has no size label, and it is display only: a start
// decision never reads it, so an old client that ignores it stays correct.
type JobReadSize struct {
	Value string `json:"value" jsonschema:"enum=S,enum=M,enum=L"`
	From  string `json:"from" jsonschema:"enum=read,enum=diff"`
}

// JobTeamRequest is a job's [factory.TeamRequested] as read: the stored
// request plus the team's display name, resolved at read time from the
// organization's teams (absent when the team is gone or unnamed).
type JobTeamRequest struct {
	factory.TeamRequested
	TeamName string `json:"team_name,omitempty"`
}

// NameTeamRequests sets team_name on every job's team_request from names
// (team id to display name), read once for the whole list.
func NameTeamRequests(jobs []Job, names map[string]string) {
	for i := range jobs {
		if tr := jobs[i].TeamRequest; tr != nil {
			tr.TeamName = names[tr.Team]
		}
	}
}

// Job is one unit of work on the floor (code: [factory.Item]).
type Job struct {
	FirstExecutedAt time.Time `json:"first_executed_at,omitzero"`
	// QueuePosition is the one-based position in the stored scheduler order
	// before search and worker-specific admission. It is absent when the
	// caller cannot see the whole floor or this job is outside that order.
	QueuePosition int `json:"queue_position,omitempty"`
	// UnassignedIntake marks an unworked, unassigned source job in Backlog.
	UnassignedIntake bool `json:"unassigned_intake,omitempty"`
	// RouteRefusal is the most recent routing refusal still kept on this job.
	RouteRefusal string `json:"route_refusal,omitempty"`
	// TeamRequest is where a routing rule's team sent this job as a request
	// ([factory.Item.TeamRequest]): the team, its intake workstream and the
	// task made there; absent on a job no rule sent to a team. Announced by
	// hello feature factory.job_team_request; its team_name by
	// factory.job_team_request_name.
	TeamRequest *JobTeamRequest `json:"team_request,omitempty"`

	// Group and Milestone are opaque labels supplied at creation.
	Group     string `json:"group,omitempty"`
	Milestone string `json:"milestone,omitempty"`
	// Context lists attachment metadata; only worker admission includes its text.
	Context []JobContext `json:"context,omitempty"`
	// RoundCostTables advertises table support only on worker admission.
	RoundCostTables bool `json:"round_cost_tables,omitempty"`
	// FailureSummaries advertises, on worker admission only, that this factory
	// reads a failure's one-line summary in a worker's report. A factory older
	// than it decodes reports strictly and refuses the whole one that carries it.
	FailureSummaries bool `json:"failure_summaries,omitempty"`
	// RoundSentBackBy advertises, on worker admission only, that this factory
	// reads a try's sent_back_by in a worker's report ([RoundLine.SentBackBy]).
	// A factory older than it decodes reports strictly and refuses the whole
	// one that carries it.
	RoundSentBackBy bool `json:"round_sent_back_by,omitempty"`
	// StepCopies advertises, on worker admission only, that this factory reads
	// a step's copies in a worker's report ([factory.StepCopies]). A factory
	// older than it decodes reports strictly and refuses the whole one that
	// carries them.
	StepCopies bool `json:"step_copies,omitempty"`
	// CopyTests advertises, on worker admission only, that this factory reads
	// each copy's row in a step's copies (copies.each, [factory.CopyTests]) in
	// a worker's report. A factory older than it decodes reports strictly and
	// refuses the whole one that carries them.
	CopyTests bool `json:"copy_tests,omitempty"`
	// StepChecks advertises, on worker admission only, that this factory
	// reads the checks a step ended in a worker's report ([factory.StepChecks]).
	StepChecks bool `json:"step_checks,omitempty"`
	// TestCases advertises, on worker admission only, that this factory reads
	// a step result's test cases in a worker's report ([factory.TestCase]).
	TestCases bool `json:"test_cases,omitempty"`
	// StepConversations advertises, on worker admission only, that this
	// factory reads finished rounds' step conversations in a worker's report
	// ([factory.StepConversation]) and keeps them per job, step and round.
	StepConversations bool `json:"step_conversations,omitempty"`
	// StepMessages advertises, on worker admission only, that this factory
	// reads a worker's receipts for step messages ([factory.StepMessageReceipt]).
	StepMessages bool `json:"step_messages,omitempty"`
	// ClaimFiles advertises, on worker admission only, that this factory
	// reads claims' evidence files in a worker's report and takes their bytes
	// at /v1/workers/{lease}/claim-files/{id}. A factory older than it decodes
	// reports strictly and refuses the whole one that carries them.
	ClaimFiles bool `json:"claim_files,omitempty"`
	// Limitations advertises, on worker admission only, that this factory
	// reads a step result's limitations ([factory.StageResult.Limitations]).
	// A factory older than it decodes reports strictly and refuses the whole
	// one that carries them.
	Limitations bool `json:"limitations,omitempty"`
	// UnchangedWrite admits a runner's verified Write comparison on a report.
	UnchangedWrite bool `json:"unchanged_write,omitempty"`
	// RoundModelCosts advertises, on worker admission only, that this factory
	// reads a step's round_model_costs in a worker's report
	// ([factory.Phase.RoundModelCosts]). A factory older than it decodes
	// reports strictly and refuses the whole one that carries them.
	RoundModelCosts bool `json:"round_model_costs,omitempty"`
	// RerunFrom lists the scopes this factory's step rerun takes
	// (factory.RerunFromScopes: "round", "start"), on a reader's job. A
	// factory older than the scopes lists none and takes no `from`.
	RerunFrom   []string `json:"rerun_from,omitempty"`
	FromJob     int      `json:"from_job,omitempty"`
	SplitFrom   int      `json:"split_from,omitempty"`
	SourceIssue string   `json:"source_issue,omitempty"`
	// RunOn is the AgentField reasoner that runs this job, "<node>.<reasoner>",
	// and AgentField the run once it was dispatched; both absent on a job
	// this factory runs itself.
	RunOn      string                 `json:"run_on,omitempty"`
	AgentField *factory.AgentFieldRun `json:"agentfield,omitempty"`
	// AgentFieldSteps are the runs behind the job's agentfield steps, by
	// step name; their executions are in steps[] under that step.
	AgentFieldSteps map[string]*factory.AgentFieldRun `json:"agentfield_steps,omitempty"`
	// WaitsOn are the jobs this one waits on, by number ([factory.Item.WaitsOn]):
	// a go-ahead starts it only once each has merged. WaitingOn is those of them
	// that have not merged yet, read from the factory's own jobs when the job is
	// read; absent from a job that waits on nothing.
	WaitsOn   []int `json:"waits_on,omitempty"`
	WaitingOn []int `json:"waiting_on,omitempty"`
	// PolicyRun is the id of the go-ahead allowance that started this job; absent
	// for a job no go-ahead started ([factory.Item.PolicyRun]).
	PolicyRun string `json:"policy_run,omitempty"`
	// Blocked is why a go-ahead that covers this job has not started it yet
	// ([factory.JobBlocked]); absent when nothing covers it or it started.
	Blocked *factory.JobBlocked `json:"blocked,omitempty"`

	// Workstream is the workstream the job belongs to and the task it is
	// there, on the job's own read (`GET /v1/jobs/{id}`) only; absent for a
	// job outside every workstream or one whose workstream the caller may not
	// view. Hello word `factory.job_workstream`.
	Workstream *JobWorkstream `json:"workstream,omitempty"`

	// Following is whether the CALLER follows this job ([ForViewer]); absent
	// is not following. Nobody else's following is ever answered.
	Following bool `json:"following,omitempty"`

	AutonomyWhy    string              `json:"autonomy_why,omitempty"`
	Autonomy       string              `json:"autonomy,omitempty"`
	FollowPR       bool                `json:"follow_pr,omitempty"`
	PublishPreview string              `json:"publish_preview,omitempty"`
	Manual         bool                `json:"manual,omitempty"`
	Effort         string              `json:"effort,omitempty"`
	FollowUp       *factory.PRFollowUp `json:"follow_up,omitempty"`
	// Wait is what the job waits on and Offers the actions the service
	// takes on it now, as the service stored them (factory.SettleWait).
	// Readers show them; none works the wait out again.
	Wait   *factory.Wait   `json:"wait,omitempty"`
	Offers []factory.Offer `json:"offers,omitempty"`
	// Acts are the public acts on the job's pull request (factory.PublicAct):
	// those that wait for the person's yes (state proposed), those the service
	// is carrying out, and the last few that are over, each with its result.
	Acts      []factory.PublicAct `json:"acts,omitempty"`
	SetupHeld bool                `json:"setup_held,omitempty"`
	// Hold is why a job that never ran waits in Backlog when nothing else on it
	// says so: `import` (it was already open when the factory was set up or
	// its repository was turned on, [factory.Item.SetupHeld]) or
	// `pick_up_off` (a factory on the person's own machine whose Pick up
	// issues is off starts no issue by itself). Absent otherwise. The state's
	// title and detail say the same in words, with what releases it.
	Hold string `json:"hold,omitempty" jsonschema:"enum=import,enum=pick_up_off"`
	// Held is a queued job its person keeps from starting: no worker takes it
	// until it is resumed. OverLimit is a queued job its person said to start
	// now, which may take one slot above its computer's Jobs at once.
	Held      bool `json:"held,omitempty"`
	OverLimit bool `json:"over_limit,omitempty"`
	// HeldByPerson is the person whose hold keeps this queued job from
	// starting, and since when ([factory.QueueHoldOf]): a person's hold,
	// apart from held_by, a computer's lease. Absent unless the job is held
	// in the queue now and the factory kept who held it. Hello word
	// `factory.job_held_by_person`.
	HeldByPerson *PersonHold `json:"held_by_person,omitempty"`
	// RepoOff says the job's repository is switched off: the factory does not
	// work on it, so the job is not on the queue, and its run, start, rerun,
	// publish and merge are absent from can and controls. Only the job's own
	// read (`GET /v1/jobs/{id}`) says it, so an open page can show why;
	// turning the repository on in Repos brings the job back as it was.
	RepoOff bool `json:"repo_off,omitempty"`
	// Checkout is how a run of the job's repository gets its folder on the
	// factory's machine ([factory.CheckoutState]): `here` (a checkout is
	// known), `will_clone` (the runner clones it on the first step) or
	// `missing` (it cannot be cloned, and a start is refused 409
	// needs_checkout). It names no path. Only the job's own read says it,
	// and only a factory that knows its machine's checkouts; absent is
	// nothing to say (no repository, or a factory whose runners keep their
	// own).
	Checkout string `json:"checkout,omitempty" jsonschema:"enum=here,enum=will_clone,enum=missing"`
	// Folder is the folder on the factory's computer a Personal job works in
	// ([factory.FolderOf]), absent for a job on a repository.
	Folder            *JobFolder        `json:"folder,omitempty"`
	Display           JobDisplay        `json:"display"`
	StatePresentation StatePresentation `json:"state_presentation"`
	Controls          JobControls       `json:"controls"`
	Assignee          string            `json:"assignee,omitempty"`
	Runner            string            `json:"runner,omitempty"`
	// RunnerSlot is which slot of Runner holds the job, one-based, as the
	// worker said at attach ([FeatureJobRunnerSlot]). It is shown and
	// withheld with Runner, and absent when the worker never said.
	RunnerSlot int `json:"runner_slot,omitempty"`

	// JobID is the opaque compatible key; Ref is display text, not an identity.
	JobID    string               `json:"id"`
	Ref      string               `json:"ref"`
	Priority *factory.JobPriority `json:"priority,omitempty"`
	// Size is the size LABEL alone, the only size a start reads. ReadSize is
	// what a surface may SHOW when there is no label; it never starts a job.
	Size          string       `json:"size,omitempty"`
	ReadSize      *JobReadSize `json:"read_size,omitempty"`
	Budget        float64      `json:"budget,omitempty"`
	StopAfterStep bool         `json:"stop_after_step,omitempty"`
	// Model is the model a person chose for this job's steps; absent, they
	// run on the factory's default (Queue.Model). Set with POST
	// /v1/jobs/{id}/model.
	Model           string `json:"model,omitempty"`
	AutomaticModels *bool  `json:"automatic_models,omitempty"`
	// FactoryModel is the factory's default model the job was last queued
	// under (factory.Spending), which a step that names no model, on a job
	// that names none, runs on; absent when the factory sets none.
	FactoryModel string                 `json:"factory_model,omitempty"`
	ModelQuote   *factory.JobModelQuote `json:"model_quote,omitempty"`
	// RetryModels lists the choices for Try again. Nil allows any model; an
	// empty slice means no eligible runner is available.
	RetryModels []string `json:"retry_models,omitzero"`
	// RunsOn is THE model the job's current or next conversation step runs on,
	// and the rung that named it ([factory.StepModel], the same resolution the
	// runner opens the step on). Absent when this factory cannot know it: no
	// pick of the job's and no default here, its runner elsewhere. A step
	// carries its own as step.runs_on. Hello word `factory.job_runs_on`.
	RunsOn *factory.ModelChoice `json:"runs_on,omitempty"`
	// Source is where the job came from ([factory.JobSource]): github with
	// `owner/repo#N` and the issue's address, a connector's or a trigger's
	// name with the job's key there. RepoURL is the address of the job's
	// repository on its forge ([factory.RepoURL]), read off an address the
	// forge gave rather than guessed from the name. Route is the routing rule
	// that decided the job and, when that rule asked the AI, its answer.
	// RouteDeclined is every other rule whose AI question was answered no,
	// with why: what a job no rule started says instead of nothing.
	// Hello word `factory.job_source`.
	Source *factory.JobSourceFacts `json:"source,omitempty"`
	// AuthorHandle is the member behind an outside author ([factory.Item.AuthorAccount])
	// whose link to that account they confirmed ([factory.IdentityLink]),
	// read from the links at each answer, so a revoked link stops naming
	// them. desk.author stays the source's own. Absent when no confirmed link
	// names the author. Hello word `factory.job_author_handle`.
	AuthorHandle string `json:"author_handle,omitempty"`
	// Origin is the AgentField node and reasoner that run the job and the
	// trigger that filed it ([factory.JobOriginOf]); absent for every other
	// job. Labels is the source's labels as a reader filters on them, with
	// `node:<node>` for an AgentField job ([factory.JobLabels]); absent when
	// there are none. Both are read facts: a worker's report never sends them.
	Origin *factory.JobOrigin `json:"origin,omitempty"`
	// StartedBy is who or what started the job ([factory.JobStartedBy]): a
	// person's handle, or the trigger, rule or source for a job no person
	// started. A read fact. Hello word `factory.job_started_by`.
	StartedBy     *factory.JobStarter `json:"started_by,omitempty"`
	Labels        []string            `json:"labels,omitempty"`
	RepoURL       string              `json:"repo_url,omitempty"`
	Route         *JobRoute           `json:"route,omitempty"`
	RouteDeclined []RouteDeclined     `json:"route_declined,omitempty"`
	// StepsDone of StepsTotal is how far the job is ([factory.StepCount]): THE
	// ONE STEP COUNT, which the Brief's own steps_done and steps_total read
	// too. A skipped step counts for neither. Hello word `factory.job_steps`.
	StepsDone  int    `json:"steps_done"`
	StepsTotal int    `json:"steps_total"`
	Reason     string `json:"reason,omitempty"`
	DoneHow    string `json:"done_how,omitempty"`
	// Rejection is the person's no that ended the job at an approval, with
	// their words; absent on every other ending. The job is then done and
	// closed here (done_how closed_locally).
	Rejection     *Rejection        `json:"rejection,omitempty"`
	DoneAt        time.Time         `json:"done_at"`
	Dismissed     bool              `json:"dismissed"`
	DismissedBy   []string          `json:"dismissed_by,omitempty"`
	WaitingFor    string            `json:"waiting_for,omitempty"`
	Overlap       []string          `json:"overlap,omitempty"`
	PublishAnyway *factory.Approval `json:"publish_anyway,omitempty"`
	Approval      *factory.Approval `json:"approval,omitempty"`
	// Estimate is what jobs like this one cost and took, measured from the
	// factory's finished jobs; absent on a finished job, on one nobody
	// scored, and while too few similar jobs finished ("no cost history yet").
	Estimate *Estimate `json:"estimate,omitempty"`
	// Scout is the job's last Look closer; absent when nobody looked.
	Scout *Scout `json:"scout,omitempty"`

	// BriefSeen is the Brief revision the CALLER last saw on this job, absent
	// for none ([ForViewer]). Nobody else's is ever answered.
	BriefSeen int `json:"brief_seen,omitempty"`

	Owners []string        `json:"owners,omitempty"`
	Change *factory.Change `json:"change,omitempty"`
	// Area is the part of the repository the job's change touched most
	// ([factory.JobArea], said by [AreaIn]): the repository's declared area,
	// or else the top-level directory with a trailing slash ("cli/"), two
	// segments deep under a container ("internal/factory/"). Absent before
	// the job changed a file, or when it changed files at the root alone.
	Area string `json:"area,omitempty"`
	// Draft is known only for source PR jobs; published PRs carry pr.draft.
	Draft *bool  `json:"draft,omitempty"`
	ID    int    `json:"document_id"`
	Repo  string `json:"repo"`
	Num   int    `json:"number"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	URL   string `json:"url,omitempty"`
	State string `json:"state"`
	// Version is how many times this job's document has been written. Zero
	// means the response has no store behind it. A verb may send it back in
	// expect so a stale page is refused instead of acting on a job that moved.
	Version int `json:"version,omitempty"`
	// Ready is the needs_you sub-state of a job that landed and waits for
	// its proof to be approved.
	Ready            bool       `json:"ready,omitempty"`
	Gate             string     `json:"gate"`
	WaitingSince     *time.Time `json:"waiting_since,omitempty"`
	AskedFirstReason string     `json:"asked_first_reason,omitempty"`
	// HouseRules are the factory's own rules the job was queued under
	// (factory.HouseRules); absent before it was first queued.
	HouseRules *factory.HouseRules `json:"house_rules,omitempty"`
	// PipelineCopy is the factory's own copy of the repository's pipeline
	// file the job was decided on (factory.PipelineCopy): its steps and
	// rules are that file's, not main's. Absent when the job runs main's
	// file. A reader's job (the queue, a job read) carries its repo, by and at
	// only; THE WHOLE FILE GOES ONLY TO THE RUNNER that pulls the job
	// ([WorkerJob]), so it reads the same rules, and a list of jobs never
	// carries every file again.
	PipelineCopy *factory.PipelineCopy `json:"pipeline_copy,omitempty"`
	// FirstRead is the job's read of its issue before work
	// ([factory.FirstReadOf]), which every step is given. ONLY THE RUNNER
	// THAT PULLS THE JOB GETS IT ([WorkerJob]); a reader reads the brief
	// through GET /v1/jobs/{id}/brief.
	FirstRead *factory.BriefVersion `json:"first_read,omitempty"`
	// BranchPrefix is how the job's new branch starts ("fx/"), stamped from
	// its repository's prefix at its first start
	// ([factory.Item.BranchPrefix]). ONLY THE RUNNER THAT PULLS THE JOB GETS IT
	// ([WorkerJob]); a worker older than the field reads pulls leniently,
	// ignores it and keeps today's prefix. Absent is the default.
	BranchPrefix string `json:"branch_prefix,omitempty"`
	// PipelineDecided says the job's pipeline file was decided at its first
	// start, for its life (factory.Item.DecidePipeline): pipeline_copy, or
	// main's file alone when that is absent. Absent before its first start.
	PipelineDecided bool `json:"pipeline_decided,omitempty"`
	// SelectedPipeline is the named pipeline selected for the job, if any.
	SelectedPipeline string `json:"selected_pipeline,omitempty"`
	// StartRules are the ask-first and never lines the job was started under
	// (factory.StartRules); RuleHold is the rule and file that make its
	// approval a person's (factory.Item.RuleHold): the plan's, by a planned
	// file, or a landed job's publication, by a file its change touches. A
	// client shows it on the approval whatever the job's mode, since in Auto
	// it also reaches AutonomyWhy but in Manual nothing else names it.
	StartRules *factory.StartRules `json:"start_rules,omitempty"`
	RuleHold   string              `json:"rule_hold,omitempty"`
	// RuleChecks is what the factory's own two checks found on the job
	// (factory.RuleChecks), for its two ◆ rows; absent before either was
	// judged.
	RuleChecks *RuleChecks `json:"rule_checks,omitempty"`
	// Protected is which protected paths a Backlog job names, judged on every
	// queue read by the start rules it would start under (JobProtected).
	// Absent is not judged: a job past the Backlog, or rules nobody could
	// read; the hello word `factory.job_protected` says a client may read it.
	Protected *JobProtected `json:"protected,omitempty"`
	// Brief is the job's brief mark: the rev of its newest kept version and
	// the brief's status, so a reader that polls the job reads the brief
	// itself (GET /v1/jobs/{id}/brief) only when one of them moves. Absent
	// while the job has only its stub, and from a factory older than the
	// brief.
	Brief      *BriefMark `json:"brief,omitempty"`
	AssignedTo string     `json:"assigned_to,omitempty"`
	Step       *StepAt    `json:"step,omitempty"`
	Steps      []Step     `json:"steps"`
	Claims     []Claim    `json:"claims,omitempty"`
	// PlannedFiles are the paths the current plan's explicit Files declaration
	// named, so the brief can say how many it planned against how many the
	// change touched. Unknown is omitted: no declaration, an ambiguous one, or
	// a plan not finished.
	PlannedFiles []string `json:"planned_files,omitempty"`
	// PlanSummary is the one line the job's finished plan opens with, as the
	// plan wrote it, at most [factory.PlanSummaryMost] long
	// ([factory.PlanSummaryOf]); absent exactly where planned_files is for
	// want of a finished plan, and for a plan that wrote no words. Hello word
	// `factory.job_plan_summary`.
	PlanSummary   string                `json:"plan_summary,omitempty"`
	Questions     []Question            `json:"questions,omitempty"`
	NeedsYou      *NeedsYou             `json:"needs_you,omitempty"`
	SpendingLimit *SpendingLimit        `json:"spending_limit,omitempty"`
	Failure       *Failure              `json:"failure,omitempty"`
	Recovery      *factory.StepRecovery `json:"recovery,omitempty"`
	Ask           *JobAsk               `json:"ask,omitempty"`
	PublishError  string                `json:"publish_error,omitempty"`
	Cost          float64               `json:"cost"`
	// LifetimeCost includes earlier runs; Cost remains the current run.
	LifetimeCost float64 `json:"lifetime_cost,omitempty"`
	// NodeCost is the part of LifetimeCost the reasoner nodes (SWE-AF, PR-AF) spent on this job through the
	// Factory meter, so a reader can split it back out of LifetimeCost.
	NodeCost  float64   `json:"node_cost,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// HeldBy is the hold on this job now. The machine and heartbeat in it are
	// set only for the caller's own machine: ALL PEER MACHINE INFORMATION IS
	// FORBIDDEN, the operator included, so another person's hold keeps who
	// and since when and nothing about the machine.
	HeldBy     *HeldBy             `json:"held_by,omitempty"`
	PR         *PR                 `json:"pr"` // Null when the worker published a comment.
	Publish    string              `json:"publish,omitempty"`
	CommentURL string              `json:"comment,omitempty"`
	HeadCommit string              `json:"head_commit,omitempty"`
	Publishing *factory.Publishing `json:"publishing,omitempty"`
	// Merge is the job's merging; absent until it has opened a pull request.
	Merge *JobMerge `json:"merge,omitempty"`
	// MergeOfferedAt is when the job's manager last offered the person the
	// merge of its open pull request again (factory_answer offer_merge), so
	// the job page brings its Merge card up anew; absent when never
	// re-offered. Hello word `factory.job_merge_offered`.
	MergeOfferedAt *time.Time `json:"merge_offered_at,omitempty"`
	// RunnerTime is the wall time runners held the job, per machine
	// [{machine?, seconds}], each hold counted once it ended; absent when none
	// has. Hello word `factory.job_runner_time`.
	RunnerTime []factory.RunnerTime `json:"runner_time,omitempty"`
	// ScheduledStart is, on a Backlog job, the start a person set for it in
	// advance; absent when none waits. Hello word
	// `factory.job_scheduled_start`.
	ScheduledStart *JobScheduledStart `json:"scheduled_start,omitempty"`
	Desk           *JobDesk           `json:"desk,omitempty"`
	// Can is computed for the caller. It is not stored on the job.
	Can Can `json:"can"`
}

// JobScheduledStart is a Backlog job's start set in advance: when it starts,
// the setter's own words for it, and who set it (with @).
type JobScheduledStart struct {
	At    time.Time `json:"at"`
	Label string    `json:"label,omitempty"`
	By    string    `json:"by"`
}

// NeedsYou is why a job is waiting, and since when. question is set for a
// free question and for out of attempts. The other kinds carry no question.
type NeedsYou struct {
	Kind         string    `json:"kind"`
	Since        time.Time `json:"since"`
	WhoCanAnswer string    `json:"who_can_answer,omitempty"`
	// Approver is, on an approval that names who it waits on, that person
	// ("@handle") or operator; who_can_answer is then approver. Absent when
	// the approval is the job's person's.
	Approver string `json:"approver,omitempty"`
	// ApproverPath is, beside Approver, the step's who_paths path that named
	// it (as the step lists it); absent when the step's own who applies.
	// Hello word `factory.job_approver_path`.
	ApproverPath string         `json:"approver_path,omitempty"`
	Question     *NeedsQuestion `json:"question,omitempty"`
	// BackTo is, on an approve_plan wait, the finished step a plan sent back
	// runs again (factory.PlanSendsBack). It is left out when there is none,
	// and also when an old document's step carries no name; can.reject_plan,
	// never this field, says whether the revision is possible. On an
	// out_of_rounds wait it is the finished step before the stuck one, which a
	// step rerun from it sends the work back to.
	BackTo string `json:"back_to,omitempty"`
	// Step is, on an approve_step wait, the step that is next and waits for
	// the person to go on, by its label when it has one, else its name.
	Step string `json:"step,omitempty"`
	// UnshownClaims is, on an out_of_rounds wait, the text of each claim the
	// stuck step's last round did not show, in its order; absent when it
	// reported none unshown. The question's words name the first few.
	UnshownClaims []string `json:"unshown_claims,omitempty"`
	// Pick is, on an out_of_rounds wait, the answer the factory expects to
	// work: "accept" when another round cannot get further
	// ([factory.RetryCannotHelp]); absent when a retry may.
	Pick string `json:"pick,omitempty"`
}

// NeedsQuestion is the ask on a needs-you kind that is a question.
// who_can_answer is anyone_with_repo or job_person. answered is set once
// somebody has answered; an open ask leaves it out.
type NeedsQuestion struct {
	ID string `json:"id"`
	// ReadID matches a prior inbox read mark only. Never use it to answer.
	ReadID       string   `json:"read_id,omitempty"`
	Kind         string   `json:"kind"`
	Text         string   `json:"text,omitempty"`
	Options      []string `json:"options,omitempty"`
	FromStep     string   `json:"from_step,omitempty"`
	Asks         string   `json:"asks,omitempty"`
	WhoCanAnswer string   `json:"who_can_answer"`
	Answered     *Answer  `json:"answered,omitempty"`
	// Pick is the option the step would take, and Why the step's reason or
	// evidence for asking, in its own words (a step's question).
	Pick string `json:"pick,omitempty"`
	Why  string `json:"why,omitempty"`
	// An AgentField run's approval (kind agentfield_approval): Body is what
	// the person approves, whole (a plan in markdown); ApprovalKind the
	// reasoner's own kind (plan_review, question, approval); Node the
	// node that waits; Round 1 for the first ask and one more after each
	// "Ask for changes"; Note the person's words that asked for this round;
	// PreviousBody the round before's body, so the change can be shown.
	Body         string `json:"body,omitempty"`
	ApprovalKind string `json:"approval_kind,omitempty"`
	Node         string `json:"node,omitempty"`
	Round        int    `json:"round,omitempty"`
	Note         string `json:"note,omitempty"`
	PreviousBody string `json:"previous_body,omitempty"`
	URL          string `json:"url,omitempty"`
}

// SpendingLimit is the cap a continue answer would raise. next_limit comes
// from codeaf: the smallest allowed budget above lifetime spend, or zero when none
// remains. spent is the job lifetime total. The app never sends next_limit
// as an answer. currency is USD.
type SpendingLimit struct {
	Limit     float64 `json:"limit"`
	Spent     float64 `json:"spent"`
	NextLimit float64 `json:"next_limit"`
	Currency  string  `json:"currency"`
}

// Failure is a step that errored. next is requeued or stopped. It is not a
// question, and the app shows it as a failure. attempts is how many tries
// the step had made. machine is the one that was holding the work.
type Failure struct {
	Rounds   int    `json:"rounds,omitempty"`
	Runner   string `json:"runner,omitempty"`
	Step     string `json:"step,omitempty"`
	Code     string `json:"code"`
	Detail   string `json:"detail,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
	Machine  string `json:"machine,omitempty"`
	Next     string `json:"next"`
	// Summary is the failure in one line (at most 90 characters), for the
	// headline; detail stays whole. Absent until the step or the job's
	// manager gave one.
	Summary string    `json:"summary,omitempty"`
	At      time.Time `json:"at"`
}

// RoundLine is one finished try of a loop step. started_at is when the try
// began, absent on a try recorded before it was. chat is the conversation it
// ran in, the same kind of id step.chat is, and like step.chat it reaches only
// the worker holding the job: every reader's job has it withheld (serve's
// withholdChats), and the app opens a round's chat through factory.job_chats.
type RoundLine struct {
	Rejected  bool      `json:"rejected,omitempty"`
	Round     int       `json:"round"`
	Summary   string    `json:"summary,omitempty"`
	At        time.Time `json:"at"`
	StartedAt time.Time `json:"started_at,omitzero"`
	Chat      string    `json:"chat,omitempty"`
	// Result and Reason are how the try ended (factory.TryResult): its
	// rule's word (clean, not clean, green, not green, proven, not proven,
	// done, not done, blocked) and a counted reason ("2 findings", "12
	// passed", "1 of 2 claims shown"). A failure closed on retry says stopped,
	// interrupted or failed from its failure code. Older tries may omit both;
	// a surface never guesses their outcome from summary.
	Result string `json:"result,omitempty"`
	Reason string `json:"reason,omitempty"`
	// SentBackBy is the step (by name) that sent this try's work back for
	// another round: an approve step answered no, or a failing check. Absent
	// when nothing sent the try back, or on a try recorded before it was kept.
	SentBackBy string `json:"sent_back_by,omitempty"`
	// Tests is the counts this try's check command reported (hello
	// factory.round_tests): command, passed, failed and skipped. Absent when
	// it reported none, and on tries recorded before it was kept.
	Tests *factory.TestCounts `json:"tests,omitempty"`
	// Cases is each test this try's check command named (hello
	// factory.round_test_cases): name, package when Go said it, verdict
	// (passed, failed, skipped), seconds when the output said them, and a
	// failure's file:line. At most factory.TestCasesMost, failures first;
	// tests gives the whole totals. Absent when the output named none.
	Cases []factory.TestCase `json:"cases,omitempty"`
	// ModelCosts is what each answering model cost in this try (hello
	// factory.round_model_costs), dearest first. The models can sum to less
	// than the try's cost: spend whose answering model is not known is in the
	// step's cost only. Absent on tries recorded before it was kept. A
	// worker's report never carries it.
	ModelCosts []RoundModelCost `json:"model_costs,omitempty"`
}

// RoundModelCost is one answering model's dollars in one try.
type RoundModelCost struct {
	Model string  `json:"model"`
	USD   float64 `json:"usd"`
}

// Can is which verbs this caller may use on this job. It follows the
// who-may-act table: the job's person for approve, run again, cancel job
// and retry publishing; anyone who can see the repo for a plain question
// and for reply. false is the app hiding the button.
type Can struct {
	// TakeOver is false where Take over is refused for good: the app engine
	// sets it on a factory whose chats this machine never serves (an
	// organization's, or one attached by address). Absent leaves the app's own
	// rule to decide, so a factory's own answers and older engines change
	// nothing.
	TakeOver       *bool `json:"take_over,omitempty"`
	PublishAnyway  bool  `json:"publish_anyway"`
	Run            bool  `json:"run"`
	StartNow       bool  `json:"start_now"`
	Stop           bool  `json:"stop"`
	Close          bool  `json:"close"`
	Reopen         bool  `json:"reopen"`
	Dismiss        bool  `json:"dismiss"`
	Drop           bool  `json:"drop"`
	ChangeAssignee bool  `json:"change_assignee"`
	Unassign       bool  `json:"unassign"`
	Nudge          bool  `json:"nudge"`
	RaiseBudget    bool  `json:"raise_budget"`
	StopAfterStep  bool  `json:"stop_after_step"`
	SpendAnswer    bool  `json:"spend_answer"`
	Undo           bool  `json:"undo"`

	Approve      bool `json:"approve"`
	RunAgain     bool `json:"run_again"`
	RunAsNew     bool `json:"run_as_new"`
	CancelJob    bool `json:"cancel_job"`
	RetryPublish bool `json:"retry_publish"`
	Answer       bool `json:"answer"`
	AssignToMe   bool `json:"assign_to_me"`
	Reply        bool `json:"reply"`
	// RejectPlan is POST /v1/jobs/{id}/reject_plan for this caller right now:
	// the job is a plan waiting for its person, the caller may answer it, its
	// run has a finished step before the approve step to send the work back
	// to (needs_you.back_to names it when the document does), and this factory
	// serves the route. A factory from before the route never sends it, which
	// reads as false: no plan revision is offered.
	RejectPlan bool `json:"reject_plan"`
	// AcceptStep is the answer `accept` to the stuck step this job waits on,
	// for this caller right now: the step reported, fell short of its rule,
	// and may be taken as it stands ([factory.OffersAccept]).
	AcceptStep bool `json:"accept_step,omitempty"`
	// Reapprove is POST /v1/jobs/{id}/reapprove for this caller right now:
	// the caller is the job's recorded person and a step of the landed job
	// waits for their acceptance ([factory.NeedsReapproval]).
	Reapprove bool `json:"reapprove,omitempty"`
	// RequestChanges permits request_changes with the person's words for a
	// waiting AgentField run's approval.
	RequestChanges bool `json:"request_changes,omitempty"`
	// ProofSendBack offers the separate estimate and confirm flow for native proof.
	ProofSendBack bool `json:"proof_send_back,omitempty"`
	// Reject is POST /v1/jobs/{id}/reject for this caller right now: the job
	// waits on an approval the caller may answer, and a no ends the job with
	// the caller's words ([factory.WaitsOnApproval]).
	Reject bool `json:"reject"`
	// Merge is the merge gate passing for the caller now: Merge would go.
	Merge bool `json:"merge"`
	// PRReady lets the job's person mark its open draft ready for review.
	PRReady bool `json:"pr_ready"`
	// Restore is POST /v1/jobs/{id}/restore (Bring back) for this caller now:
	// the job was dropped and the caller may act on it. A factory from before
	// the route never sends it, which reads as false.
	Restore bool `json:"restore"`
	// Hold is POST /v1/jobs/{id}/pause on a queued job for this caller now:
	// the job waits in the queue and its person may keep it from starting.
	// Resume is POST /v1/jobs/{id}/resume on a job held that way. A factory
	// from before Hold never sends either, which reads as false.
	Hold   bool `json:"hold"`
	Resume bool `json:"resume"`
	// OpenPR is POST /v1/jobs/{id}/open_pr for this caller now: a finished
	// folder job whose folder has a GitHub remote, on a factory with GitHub
	// connected ([factory.FolderPROffered]). Absent everywhere else.
	OpenPR bool `json:"open_pr,omitempty"`
}

// JobFolder is where a folder job's work is: the folder, the branch its work
// is on there, and the pull request a person opened from it, if one was.
type JobFolder struct {
	Path   string               `json:"path"`
	Branch string               `json:"branch,omitempty"`
	PR     *factory.PublishedPR `json:"pr,omitempty"`
}

// JobAsk is how the job was requested. A GitHub issue fills issue and text.
// Work typed in the app or the TUI fills text, by, at and source.
type JobAsk struct {
	Text    string             `json:"text,omitempty"`
	By      string             `json:"by,omitempty"`
	At      *time.Time         `json:"at,omitempty"`
	Source  string             `json:"source,omitempty"`
	FromRef *factory.SourceRef `json:"from_ref,omitempty"`
	Issue   *AskIssue          `json:"issue,omitempty"`
}

// AskIssue is the GitHub issue a job was started from.
type AskIssue struct {
	Number int    `json:"number"`
	URL    string `json:"url,omitempty"`
	Title  string `json:"title,omitempty"`
}

// NeedsYouGroup is one needs-you kind and the jobs waiting in it, in floor
// order. Kinds with nothing waiting are left out.
type NeedsYouGroup struct {
	Kind string `json:"kind"`
	Jobs []int  `json:"jobs"`
}

// JobDesk is what the TUI page reads off a job that the dashboard does not
// draw (DESIGN-BRIEF §5: triage, tier, origin, labels, checks, comments,
// files and activity are code-only on the dashboard).
type JobDesk struct {
	// SourceRef is the job's identity on a source outside the forge
	// ([factory.Item.SourceRef]), as kept; a page reads job.source instead.
	SourceRef string `json:"source_ref,omitempty"`
	// EngineState preserves old documents without adding a sixth public state.
	EngineState string               `json:"engine_state,omitempty"`
	Priority    *factory.JobPriority `json:"priority,omitempty"`
	DoneHow     string               `json:"done_how,omitempty"`
	Approval    *factory.Approval    `json:"approval,omitempty"`
	// PolicyGroup is the group whose policy started the job ([factory.Item.PolicyGroup]).
	PolicyGroup   string             `json:"policy_group,omitempty"`
	PersonStopped *bool              `json:"person_stopped,omitempty"`
	Rejection     *factory.Rejection `json:"rejection,omitempty"`
	StopUndo      *factory.StopUndo  `json:"stop_undo,omitempty"`

	ChangeBase      string    `json:"change_base,omitempty"`
	Thread          []Message `json:"thread,omitempty"`
	WorktreeMachine string    `json:"worktree_machine,omitempty"`
	Publishing      bool      `json:"publishing,omitempty"`
	Product         string    `json:"product,omitempty"`
	Places          []string  `json:"places,omitempty"`
	Body            string    `json:"body,omitempty"`
	Author          string    `json:"author,omitempty"`
	// The routing facts stay separate so a round trip cannot turn a local
	// Take into a forge assignment or forget who started the work.
	Assignee string `json:"assignee,omitempty"`
	Starter  string `json:"starter,omitempty"`
	Taker    string `json:"taker,omitempty"`

	// StartedBy is the job's latest start: who it was made for, how
	// (factory.StartBy*), and when. Absent on a job not started since the
	// factory began keeping it. Hello word `factory.job_started_by`.
	StartedBy *factory.JobStart `json:"started_by,omitempty"`

	// Assignees is the forge's assignee set, a fact apart from the routing
	// facts above: absent means unknown, [] means the forge said nobody.
	Assignees []string  `json:"assignees,omitzero"`
	Tier      string    `json:"tier,omitempty"`
	Origin    string    `json:"origin,omitempty"`
	Synced    bool      `json:"synced,omitempty"`
	ChangedAt time.Time `json:"changed_at"`
	Triage    Triage    `json:"triage"`
	Cap       float64   `json:"cap,omitempty"`
	// CapChosen travels so a runner's read of the rules after its clone keeps a
	// person's budget ([factory.Item.CapChosen]).
	CapChosen bool      `json:"cap_chosen,omitempty"`
	Policy    []Claim   `json:"policy,omitempty"`
	Marked    bool      `json:"marked,omitempty"`
	Labels    []string  `json:"labels,omitempty"`
	Checks    string    `json:"checks,omitempty"`
	Diff      string    `json:"diff,omitempty"`
	Adapted   []string  `json:"adapted,omitempty"`
	Notes     []string  `json:"notes,omitempty"`
	Talk      string    `json:"talk,omitempty"`
	Heard     time.Time `json:"heard"`
	// Comments has no omitempty ON PURPOSE: null is not read yet, and [] is
	// read with nothing said ([factory.Item.Comments]).
	Comments []Comment `json:"comments"`
	// CommentReads is what the job's manager did with each new comment, by
	// the comment's id ([factory.ReadComments]); absent is none.
	CommentReads []factory.CommentRead `json:"comment_reads,omitempty"`
	Files        []File                `json:"files,omitempty"`
	CheckRuns    []CheckRun            `json:"check_runs,omitempty"`
	Base         string                `json:"base,omitempty"`
	Head         string                `json:"head,omitempty"`
	HeadSHA      string                `json:"head_sha,omitempty"`
	Activity     []Activity            `json:"activity,omitempty"`
	Run          *Run                  `json:"run,omitempty"`
}

// Run is a job's bench: the stream's facts that are not per step (desk). Nil
// is a job that never ran.
type Run struct {
	Started  time.Time `json:"started"`
	Ended    time.Time `json:"ended"`
	Activity []int     `json:"activity,omitempty"`
	Log      []LogLine `json:"log,omitempty"`
	Paused   bool      `json:"paused,omitempty"`
	Findings int       `json:"findings,omitempty"`
	Bench    int       `json:"bench,omitempty"`
	Room     string    `json:"room,omitempty"`
}

// StepAt is where a running job stands: step index of count, by name.
type StepAt struct {
	Label string `json:"label,omitempty"`
	Index int    `json:"index"`
	Count int    `json:"count"`
	Name  string `json:"name"`
}

// Step is one step of one job: its definition and how its run went. A step
// may be in the job's pipeline, in its run, or both; the two flags say which,
// so the codec can give each half back to its own list.
type Step struct {
	SkipReason string `json:"skip_reason,omitempty"`
	// RoundCosts is carried only on worker admission; readers retain one Cost.
	RoundCosts map[int]float64 `json:"round_costs,omitempty"`
	// RoundModelCosts is carried only on worker admission, so a runner that
	// revives the step keeps adding to it ([factory.Phase.RoundModelCosts]).
	RoundModelCosts map[int]map[string]float64 `json:"round_model_costs,omitempty"`
	// Files is the plan answer. An explicit empty list stays (it means unknown,
	// and prose can't fill it in). With no list the field is left out, as an
	// older factory refuses unknown fields.
	Files      []string `json:"files,omitzero"`
	RoundLimit int      `json:"round_limit,omitempty"`
	// RetryModel crosses on worker admission only.
	RetryModel   string                    `json:"retry_model,omitempty"`
	Verification *factory.StepVerification `json:"verification,omitempty"`
	Tests        *factory.TestCounts       `json:"tests,omitempty"`
	StepDef
	State   string      `json:"state"`
	Round   int         `json:"round,omitempty"`
	Result  string      `json:"result,omitempty"`
	Rounds  []RoundLine `json:"rounds,omitempty"`
	Failure *Failure    `json:"failure,omitempty"`
	Cost    float64     `json:"cost,omitempty"`
	At      *time.Time  `json:"at,omitempty"`    // when the step ended; absent until it does
	Note    string      `json:"note,omitempty"`  // desk
	Tasks   int         `json:"tasks,omitempty"` // desk

	// Copies is a fanned-out step's copies, {done, total}, in its latest
	// round; absent when it handed out none (hello factory.step_copies).
	Copies *factory.StepCopies `json:"copies,omitempty"`

	// CheckResults is the verification checks the step ran and saw end in its
	// latest round, {passed, failed, checks}; absent before any ended (hello
	// factory.step_check_results).
	CheckResults *factory.StepChecks `json:"check_results,omitempty"`

	LeftMS int64  `json:"left_ms,omitempty"` // desk
	Chat   string `json:"chat,omitempty"`    // desk
	// StartedAt is when the step's latest round began: absent while the step
	// has not started, and on a step recorded before it was kept. With at it
	// bounds the round the step is in or last ran; each earlier round has its
	// own in rounds.
	StartedAt *time.Time `json:"started_at,omitempty"`
	// Model is the model the step's conversation ran on, once it ran.
	Model string `json:"model,omitempty"`
	// Passed is who passed an approve step, once it is done: the manager (in
	// Auto) or a person (by handle when known), and the manager's sentence
	// when it judged a `manager when` condition. Absent on every other step.
	Passed *StepPassed `json:"passed,omitempty"`
	// RunsOn is the model a conversation step that has not finished runs on
	// next, and the rung that named it ([factory.StepModel]); absent on a
	// finished, skipped or non-conversation step, and where this factory
	// cannot know it. ONLY A READER'S JOB CARRIES IT: a worker's report never
	// does, so an older factory never meets it.
	RunsOn *factory.ModelChoice `json:"runs_on,omitempty"`
	// Rerun prices the step's next automatic round before it runs
	// ([factory.RerunQuote]): usd is what its last finished round cost, round
	// the round it prices, and left how many more automatic rounds the step's
	// bound allows, that one included (0: only a person's try again runs it). Absent on a step that does not loop, has not
	// finished a round, or is done. ONLY A READER'S JOB CARRIES IT.
	Rerun      *StepRerun `json:"rerun,omitempty"`
	Handle     string     `json:"handle,omitempty"` // desk
	RunKind    string     `json:"run_kind,omitempty"`
	InPipeline bool       `json:"in_pipeline"`
	InRun      bool       `json:"in_run"`
	// Report is the step's whole last report (done, findings, claims, notes,
	// output, exit), in the words a worker reports one with. ONLY THE WORKER'S
	// PULL CARRIES IT ([WorkerJob]): the runner that takes a job on hands the
	// steps after it everything the steps before them found, and a reader has
	// result, cost, tests and model already. A step without it (a pull from a
	// factory older than the field) is read from result as before.
	Report *StepResult `json:"report,omitempty"`
	// Accepted is the step's accept record, on a worker's pull only
	// ([WorkerJob]): the runner that holds the job rebuilds every earlier
	// step from the pull, and its Proof carries an accepted failure only from
	// that record.
	Accepted *factory.StepAcceptance `json:"accepted,omitempty"`
	// NeedsReapproval says the step was accepted before codeaf recorded who
	// accepted, so its acceptance counts for nothing until the job's owner
	// approves it again ([factory.NeedsReapproval], door reapprove).
	NeedsReapproval bool `json:"needs_reapproval,omitempty"`
	// Whole is the step's rounds summed ([factory.WholeOf]): how many it
	// ran, every round's cost and the time they took, each sum present only
	// when every round behind it is known. ONLY A READER'S JOB CARRIES IT
	// ([FromItem]); a worker's report never does. Hello word
	// `factory.step_whole`.
	Whole *factory.StepWhole `json:"whole,omitempty"`
}

// StepPassed is who passed an approve step ([Step.Passed]).
type StepPassed struct {
	By     string `json:"by"` // manager, person or rule
	Handle string `json:"handle,omitempty"`
	Why    string `json:"why,omitempty"`
	// Rule is the until word of a step its own rule passed (by "rule"), such
	// as clean (hello factory.step_passed_any).
	Rule string `json:"rule,omitempty"`
	// Accepted says the step was taken as it stands at the accept door rather
	// than passing its rule; by is who accepted it (hello
	// factory.step_passed_any).
	Accepted bool `json:"accepted,omitempty"`
	// Waived is, on a step taken as it stands, the claims it had not shown:
	// a proof accepted as is waives them ([factory.StepAcceptance.Waived]).
	Waived []string `json:"waived,omitempty"`
}

// Claim is one row of a proof sheet.
type Claim struct {
	Text     string    `json:"text"`
	Evidence *Evidence `json:"evidence,omitempty"`
	Proven   bool      `json:"proven"`
	// Check is the exact command of the check the claim's evidence ran
	// ([factory.Claim.Check]); it is the check's ID.
	Check string `json:"check,omitempty"`
	// Carried is where the factory carried the claim as accepted from
	// ([factory.CarryAccepted]). A reader checks it against the job's own
	// record ([factory.CarriedHolds]); it is never taken on its own word.
	Carried *factory.CarriedAcceptance `json:"carried,omitempty"`
	// Round is the round of the step that reported the claim, from 1. Absent
	// on a claim recorded before rounds were kept. Hello factory.claim_round.
	Round int `json:"round,omitempty"`
}

// StepRerun is the price of a step's next round, from its last one.
type StepRerun struct {
	USD   float64 `json:"usd"`
	Round int     `json:"round"`
	Left  int     `json:"left"`
}

// Evidence is what shows a claim, in its own medium.
type Evidence struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
	// Files are the files the evidence produced, kept with the job
	// ([factory.ClaimFile]); factory.claim_file hands one's bytes over by its
	// id. Absent for none. Hello factory.claim_files.
	Files []EvidenceFile `json:"files,omitempty"`
}

// EvidenceFile is one file a claim's evidence produced. Media is sniffed from
// its bytes; width and height are an image's, absent when unknown.
type EvidenceFile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Media  string `json:"media"`
	Size   int64  `json:"size"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// ClaimFileData is one claim file's bytes as a reader is handed them
// (GET /v1/jobs/{id}/files/{file}); Data is base64 on the wire.
type ClaimFileData struct {
	Name  string `json:"name"`
	Media string `json:"media"`
	Size  int64  `json:"size"`
	Data  []byte `json:"data"`
}

// ClaimFileReadMaxBytes bounds a reader's answer to one claim file: its
// largest bytes in base64, with room for the rest of the body.
const ClaimFileReadMaxBytes = (factory.ClaimFileMost+2)/3*4 + 64<<10

// Question kinds the codec gives a question that is not the floor's own
// [factory.Item.QKind].
const (
	// QuestionAsked marks the question a step put to the manager
	// ([factory.Item.Asking]).
	QuestionAsked = "asked"
)

// Question is a question a job waits on. The shape lives with the job so an
// open ask and an answered one cannot drift.
type Question = factory.Question

// Expect is the job a caller last read. Every job verb accepts one.
// Content decisions refuse mismatches. Progress-tolerant verbs keep their own
// guards; budget edits compare budget history instead of run progress.
type Expect struct {
	State   string `json:"state,omitempty"`
	Step    string `json:"step,omitempty"`
	Version *int   `json:"version,omitempty"`
}

// Answer preserves who answered, when, and the factory event.
type Answer = factory.Answer

// PR is the pull request a job opened. State is open, merged or closed once
// a poll has read it again. Empty state is a receipt from before that read.
// The job's state stays done; this field is how a reader tells PR open from
// Merged. Contract stays 2.
type PR struct {
	FeedbackItems   []factory.PRFeedback    `json:"feedback_items,omitempty"`
	FeedbackTracked bool                    `json:"feedback_tracked,omitempty"`
	Problems        []factory.PRReadProblem `json:"problems,omitempty"`
	ReadinessKey    string                  `json:"readiness_key,omitempty"`
	BaseSHA         string                  `json:"base_sha,omitempty"`
	Feedback        string                  `json:"feedback,omitempty"`
	CheckRuns       []CheckRun              `json:"check_runs,omitempty"`
	Conflict        bool                    `json:"conflict,omitempty"`
	Draft           bool                    `json:"draft"`
	Number          int                     `json:"number"`
	URL             string                  `json:"url"`
	CI              string                  `json:"ci,omitempty"`
	State           string                  `json:"state,omitempty"`
	MergedBy        string                  `json:"merged_by,omitempty"`
	MergedAt        *time.Time              `json:"merged_at,omitempty"`
	ReviewDecision  string                  `json:"review_decision,omitempty"`
	Reviews         []PRReview              `json:"reviews,omitempty"`
	RequiredReviews int                     `json:"required_reviews,omitempty"`
	Checks          *PRChecks               `json:"checks,omitempty"`
	// HeadSHA, Mergeable ("yes", "no", "" unknown), ChecksRead and ReviewsRead
	// are the facts the merge gate reads; see factory.MergeGate.
	HeadSHA     string `json:"head_sha,omitempty"`
	Mergeable   string `json:"mergeable,omitempty"`
	ChecksRead  bool   `json:"checks_read,omitempty"`
	ReviewsRead bool   `json:"reviews_read,omitempty"`
	// NoWorkflows, NoChecksSince and NoChecks are the no-checks fact as
	// factory.SettleNoChecks keeps it; NoChecks is the settled one.
	NoWorkflows   bool       `json:"no_workflows,omitempty"`
	NoChecksSince *time.Time `json:"no_checks_since,omitempty"`
	NoChecks      bool       `json:"no_checks,omitempty"`
	// HeadBranch is the branch the pull request comes from.
	HeadBranch string `json:"head_branch,omitempty"`
	// BaseBranch is the branch the pull request asks to merge into, as the
	// forge names it; Follow PR's base sync merges its live head.
	BaseBranch string `json:"base_branch,omitempty"`
	// Title is the pull request's title once a public act has edited it.
	Title string `json:"title,omitempty"`
	// ForgeTitle is the pull request's title as the forge showed it at the
	// factory's last read ([factory.PullRequest.ForgeTitle]), whoever wrote
	// it; absent before that read. A read fact: a worker's report never sends
	// it. Hello word `factory.pr_forge_title`.
	ForgeTitle string `json:"forge_title,omitempty"`
	// Body is the pull request's description once a public act has edited
	// it; a repair push leaves it as it is.
	Body string `json:"body,omitempty"`
	// Files is the pull request's own file list as the forge reports it, each
	// path with its status (added, modified, removed, renamed, ...), at most
	// [factory.PRFilesMost] of FilesTotal, read on the commit FilesHead. A
	// client shows the list only while FilesHead is HeadSHA; a list for an
	// older head is stale and never describes the head Merge is pressed on.
	Files      []factory.ChangedFile `json:"files,omitempty"`
	FilesTotal int                   `json:"files_total,omitempty"`
	FilesHead  string                `json:"files_head,omitempty"`
}

// MergeConfirmation captures only what the person reviewed. The authenticated
// initiator and confirmation time are assigned by the server.
type MergeConfirmation struct {
	Confirmed  bool    `json:"confirmed,omitempty"`
	Repo       string  `json:"repo,omitempty"`
	PR         int     `json:"pr,omitempty"`
	BaseBranch string  `json:"base_branch,omitempty"`
	Commit     string  `json:"commit"`
	Expect     *Expect `json:"expect"`
}

// JobMerge carries a method, current or failed attempt, and blockers.
// Auto and Rules are kept only for compatibility with historical responses.
type JobMerge struct {
	Auto    bool         `json:"auto,omitempty"`
	Method  string       `json:"method,omitempty"`
	Run     *JobMergeRun `json:"run,omitempty"`
	Blocked string       `json:"blocked,omitempty"`

	// Legacy pipeline rules do not authorize merges.
	Rules []factory.MergeRule `json:"rules,omitempty"`
}

// JobMergeRun is [factory.MergeRun] on the wire.
type JobMergeRun struct {
	Confirmed  bool       `json:"confirmed,omitempty"`
	Repo       string     `json:"repo,omitempty"`
	PR         int        `json:"pr,omitempty"`
	BaseBranch string     `json:"base_branch,omitempty"`
	State      string     `json:"state"`
	By         string     `json:"by,omitempty"`
	Auto       bool       `json:"auto,omitempty"`
	Rule       string     `json:"rule,omitempty"`
	Why        string     `json:"why,omitempty"`
	Commit     string     `json:"commit,omitempty"`
	Method     string     `json:"method,omitempty"`
	At         *time.Time `json:"at,omitempty"`
	UndoUntil  *time.Time `json:"undo_until,omitempty"`

	// RuleName is the named merge rule that let this automatic merge
	// through ([FeatureMergeRules]); absent for a person's merge and an
	// auto-merge with no rules.
	RuleName string `json:"rule_name,omitempty"`
}

// PRReview is one review on a pull request the factory opened.
type PRReview struct {
	Body  string    `json:"body,omitempty"`
	URL   string    `json:"url,omitempty"`
	By    string    `json:"by"`
	State string    `json:"state"`
	At    time.Time `json:"at"`
	// Association is GitHub's word for the reviewer's standing on the
	// repository; Untrusted says it carries no write access.
	Association string `json:"association,omitempty"`
	Untrusted   bool   `json:"untrusted,omitempty"`
	// Comments is how many inline comments the reviewer left in this review
	// that the factory reads as feedback (bare thanks, +1 and the factory's
	// own posts are not counted): present, zero included, only when the
	// pull request's feedback was read and GitHub named the review; absent
	// is unknown. A read fact: a worker's report never sends it. Hello word
	// `factory.pr_review_comments`.
	Comments *int `json:"comments,omitempty"`
}

// RuleChecks is what the factory's own two checks found on a job, each
// "passed" (nothing a rule guards, the job went on by itself) or "asked" (a
// rule made it wait for a person), absent when not judged. Start is the start
// rules', judged only when the factory started the job on its own; Publish is
// the change's, judged when its run landed, on the commit PublishHead: it
// speaks for the job's change only while that is still head_commit, which the
// client compares (the wire sends the finding as kept, stale or not).
type RuleChecks struct {
	Start       string `json:"start,omitempty"`
	Publish     string `json:"publish,omitempty"`
	PublishHead string `json:"publish_head,omitempty"`
}

// JobProtected is the protected paths (the rules' ask-first path lines and
// never paths, as written) that the paths a job names touch: its issue, its
// comments, its plan and its pull request's files, matched as a start
// matches them. Empty paths is a job that names none, which is not proof its
// change will touch none: a job's plan is checked again before it goes on.
type JobProtected struct {
	Paths []string `json:"paths"`
}

// PRChecks is the check-run summary. A zero count is omitted.
type PRChecks struct {
	Passed  int `json:"passed,omitempty"`
	Failed  int `json:"failed,omitempty"`
	Pending int `json:"pending,omitempty"`
}

// Triage is the cheap read made on arrival (desk; never shown as risk on the
// dashboard).
type Triage struct {
	Type         string    `json:"type,omitempty"`
	Size         string    `json:"size,omitempty"`
	SizeFrom     string    `json:"size_from,omitempty"`
	Area         string    `json:"area,omitempty"`
	Readiness    int       `json:"readiness,omitempty"`
	Rubric       *Rubric   `json:"rubric,omitempty"`
	DupOf        int       `json:"dup_of,omitempty"`
	Risk         []string  `json:"risk,omitempty"`
	Read         string    `json:"read,omitempty"`
	Questions    []string  `json:"questions,omitempty"`
	Dup          string    `json:"dup,omitempty"`
	Priority     int       `json:"priority,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	TriagedAt    time.Time `json:"triaged_at"`
	StartJudged  bool      `json:"start_judged,omitempty"`
	StartMatched []string  `json:"start_matched,omitempty"`
	StartPaths   []string  `json:"start_paths,omitempty"`
	StartRules   []string  `json:"start_rules,omitempty"`
}

// Rubric is how complex a job is (desk): five factors scored 0..2, their sum
// and its band (with the neighbouring band when the sum sits on an edge), and who scored it: "read" (the arrival read, text only) or
// "scout" (Look closer, with the repository). A factor marked low was judged
// without seeing what it is about. A model never writes a price.
type Rubric struct {
	Scope      Factor `json:"scope"`
	Clarity    Factor `json:"clarity"`
	Coupling   Factor `json:"coupling"`
	Proof      Factor `json:"proof"`
	Novelty    Factor `json:"novelty"`
	From       string `json:"from"`
	Complexity int    `json:"complexity"`
	Band       string `json:"band"`
	// BandNear is the band one point away when the sum sits on an edge
	// (3 or 4, 6 or 7): the desk shows "small–medium" there, not one band.
	BandNear string `json:"band_near,omitempty"`
}

// Factor is one rubric factor (desk).
type Factor struct {
	Score int    `json:"score"`
	Why   string `json:"why,omitempty"`
	Low   bool   `json:"low,omitempty"`
	// Cite is a scout's evidence, `path:line`, checked to exist.
	Cite string `json:"cite,omitempty"`
}

// Scout is a job's Look closer (desk): what a model with read-only tools on
// the repository found. Every path in it exists at head; dropped counts the
// paths the answer named that did not (cited is all it named). stale says the
// issue's text changed since. usd, calls, model and took_ms are the look's own
// receipt; at is when it was written.
type Scout struct {
	Files    []ScoutFile `json:"files,omitempty"`
	Plan     []string    `json:"plan,omitempty"`
	Unknowns []string    `json:"unknowns,omitempty"`
	Tests    []string    `json:"tests,omitempty"`
	Rubric   *Rubric     `json:"rubric,omitempty"`
	Cited    int         `json:"cited,omitempty"`
	Dropped  int         `json:"dropped,omitempty"`
	Calls    int         `json:"calls,omitempty"`
	USD      float64     `json:"usd,omitempty"`
	Model    string      `json:"model,omitempty"`
	TookMS   int64       `json:"took_ms,omitempty"`
	Body     string      `json:"body"`
	Head     string      `json:"head"`
	At       time.Time   `json:"at"`
	Stale    bool        `json:"stale,omitempty"`
}

// ReadResult is POST /v1/read's answer, a person's Read of chosen jobs: the
// jobs read now, those skipped (already read, not an issue job, not visible,
// or over the most one read takes) and those whose model call failed, left
// unread to try again.
type ReadResult struct {
	Read    []int `json:"read"`
	Skipped []int `json:"skipped"`
	Failed  []int `json:"failed"`
}

// ReadMost is the most jobs one POST /v1/read reads; the rest are skipped.
const ReadMost = 20

// ScoutWall is the most time one look closer runs before it must answer.
const ScoutWall = time.Minute

// ScoutLook is POST /v1/jobs/{id}/scout's answer: the job's scout, and
// cached when it is the kept look of the same issue text at the same head,
// which cost nothing.
type ScoutLook struct {
	Factory Factory `json:"factory"`
	Job     int     `json:"job"`
	Cached  bool    `json:"cached"`
	Scout   Scout   `json:"scout"`
}

// The reasons Look closer refuses with.
const (
	// ReasonLimit (429): the month's AI limit or the repository's daily
	// scout limit is reached; the error says which.
	ReasonLimit = "limit"
	// ReasonNoAnswer (502): the scout spent its budget without an answer.
	ReasonNoAnswer = "no_answer"
)

// ScoutFile is one file or folder a scout expects the work to change.
type ScoutFile struct {
	Path string `json:"path"`
	Why  string `json:"why,omitempty"`
}

// LogLine is one line of a run's grain (desk).
type LogLine struct {
	Kind  string    `json:"kind,omitempty"`
	At    time.Time `json:"at"`
	Glyph string    `json:"glyph,omitempty"`
	Tone  string    `json:"tone,omitempty"`
	Text  string    `json:"text"`
}

// Comment is one thing said on a job's source (desk). ID and URL are
// GitHub's, absent on a comment read before they were kept; tier is the
// author's standing on the repository (owner, collaborator or stranger),
// absent until it is read; by_factory marks the factory's own publication.
type Comment struct {
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	At        time.Time `json:"at"`
	ID        string    `json:"id,omitempty"`
	URL       string    `json:"url,omitempty"`
	Tier      string    `json:"tier,omitempty"`
	ByFactory bool      `json:"by_factory,omitempty"`
}

// EndpointNotFound is a factory's sentence for a route it does not have. A
// client tells an older factory from a refusal by it, so the words never change.
const EndpointNotFound = "factory endpoint not found"

// IssueCommentRequest is a person's comment on the job's GitHub issue,
// posted as that person (POST /v1/jobs/{id}/issue_comment).
type IssueCommentRequest struct {
	Body string `json:"body"`
}

// IssueCommentPosted is GitHub's receipt for one posted comment.
type IssueCommentPosted struct {
	Factory Factory `json:"factory"`
	Job     int     `json:"job"`
	Comment Comment `json:"comment"`
}

// File is one file a pull request changes (desk).
type File struct {
	Path    string `json:"path"`
	Added   int    `json:"added,omitempty"`
	Removed int    `json:"removed,omitempty"`
}

// CheckRun is one check on a pull request's head (desk).
type CheckRun struct {
	Source string `json:"source,omitempty"`
	Name   string `json:"name"`
	State  string `json:"state"`
	URL    string `json:"url,omitempty"`
	// StartedAt and CompletedAt are when the forge says the check began and
	// finished ([factory.CheckRun]); each absent when the forge gave none. A
	// client shows a duration only when both are present. They are read
	// facts: a worker's report never sends them ([FromRunReport]).
	// Hello word `factory.check_run_times`.
	StartedAt   *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// Activity is one line of a job's own short history (desk).
type Activity struct {
	At   time.Time `json:"at"`
	What string    `json:"what"`
}

// Message is one line of a job's manager thread.
type Message = factory.Message

// Event is one line of the record: who did what to which job, at what cost.
type Event = record.Event

// Machine status words on GET /v1/me.
const (
	MachineBusy    = "busy"
	MachineIdle    = "idle"
	MachineOffline = "offline"
)

// Machine is one of the caller's own codeaf processes, as GET /v1/me lists it.
// Another person's machine is not a row here; it shows up only as a job's
// [HeldBy] when the caller can see that job.
type Machine struct {
	Name          string    `json:"name"`
	OS            string    `json:"os"`
	CodeafVersion string    `json:"codeaf_version"`
	Status        string    `json:"status"`
	Job           int       `json:"job,omitempty"`
	LastHeartbeat time.Time `json:"last_heartbeat"`
}

// HeldBy is the live hold on a job: which machine, whose, when it last
// renewed, and when the hold began.
type HeldBy struct {
	Machine     string    `json:"machine"`
	Handle      string    `json:"handle"`
	HeartbeatAt time.Time `json:"heartbeat_at"`
	Since       time.Time `json:"since"`
}

// JobWorkstream is the workstream a job belongs to ([Job.Workstream]): its id
// and name, and the job's task id there (`job:<n>`, as the workstream's tasks
// name it), absent when the workstream hid that task.
type JobWorkstream struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Task string `json:"task,omitempty"`
}

// PersonHold is a person's hold on a queued job ([Job.HeldByPerson]).
type PersonHold struct {
	Handle string    `json:"handle"`
	Since  time.Time `json:"since"`
}

// Worker is a codeaf that pulls jobs from the factory. GET /v1/me lists
// [Machine] rows instead; this shape is the older capacity list and stays
// so a field already on the wire is not renamed.
type Worker struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Handle string `json:"handle"`
	Status string `json:"status"`
	Job    int    `json:"job,omitempty"`
}

// DryRun is what a repository's pipeline file would do to the jobs on the
// floor now. WouldWait is every backlog job that would neither start nor
// ask, with the reason it is waiting.
type DryRun struct {
	WouldStart []int `json:"would_start"`
	WouldAsk   []Ask `json:"would_ask"`
	WouldWait  []Ask `json:"would_wait"`
	// CostJobs is how many finished jobs of this repository the measured
	// cost can see; under five, the page says "no cost history yet".
	CostJobs int `json:"cost_jobs"`
}

// Ask is one job the pipeline would ask about first, and why.
type Ask struct {
	Job    int    `json:"job"`
	Reason string `json:"reason"`
}

// Approve names the exact head that the person saw. An empty commit is kept
// only for jobs from older machines that have never reported their head.
type Approve struct {
	Words  string  `json:"words,omitempty"`
	Commit string  `json:"commit"`
	Edited bool    `json:"edited,omitempty"`
	Expect *Expect `json:"expect,omitempty"`
}

// Rejection is a job's ending by a person's rejection on the wire.
type Rejection struct {
	By    string    `json:"by,omitempty"`
	Words string    `json:"words,omitempty"`
	At    time.Time `json:"at"`
}

// Reject is the body of POST /v1/jobs/{id}/reject: the person's rejection of
// what the job waits on them to approve. The job ends, closed as rejected,
// with Words on it. Words may be empty and are at most [MaxRejectPlanWords]
// characters.
type Reject struct {
	Words  string  `json:"words,omitempty"`
	Expect *Expect `json:"expect,omitempty"`
}

// MaxRejectPlanWords is the most characters (runes) the words of a plan sent
// back may carry, after trimming.
const MaxRejectPlanWords = 4000

// RejectPlan is the body of POST /v1/jobs/{id}/reject_plan: what to change in
// the plan, required, and the page the person reviewed. Expect.Version and
// Expect.State (needs_you) are required, because the revision is written only
// on that exact document.
type RejectPlan struct {
	Words  string  `json:"words"`
	Expect *Expect `json:"expect"`
}

// LiveEvent is the small typed JSON payload on GET /v1/events. The SSE event
// name selects its fields; the durable id rides in the frame's id line.
type LiveEvent = live.Payload

// JobStateEvent names a projected job state and its current explanation.
type JobStateEvent = live.StatePayload

// PublishedEvent is the PR receipt, with pr null for an issue comment.
type PublishedEvent = live.PublishedPayload

// PublishFailedEvent names the failure code or the report's reason.
type PublishFailedEvent = live.FailedPayload

// BriefMark says which brief a job has now ([Job.Brief]).
type BriefMark struct {
	Rev    int    `json:"rev"`
	Status string `json:"status"`
}

// SpendAnswer answers only a spending hold at the revision the person read.
type SpendAnswer struct {
	CarryOn *bool   `json:"carry_on"`
	Expect  *Expect `json:"expect"`
}
