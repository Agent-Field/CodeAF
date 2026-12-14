// Package factory is the vocabulary of the factory floor: what the surface
// draws and what a person may do to it, with NO engine behind it. The engine
// arrives through [Seam]: [LocalSeam] over the person's own store, or
// [FixtureSeam]'s still floor for drawing and tests.
//
// THE TWO LAYERS. A [Recipe] is a fixed, ordered list of stages written once
// per repo or team. A run is that recipe compiled into tasks; the inside of a
// stage is dynamic (split, parallel, fix tasks, a parked question) and nothing
// inside a stage can add a stage, except plan, within the bounds [Adapt] holds
// it to and the one word the recipe gives each kind ([AdaptMode]). Loops are a
// condition on a stage ([Stage.Until] with [Stage.Max]), never an edge. There
// is no graph for a person to draw.
//
// NO MODEL ON A STAGE. A stage runs as an ordinary task with the ordinary crew:
// worker, planner and checker picked for the class of work (internal/crewroute).
// The one word a person may add is effort ([Stage.Effort]); pins and `redo
// stronger` remain the room's own doors, during or after a run.
//
// ONE POOL. Money is the item's cap and the day's rail, never a knob per stage.
package factory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// RouteAnswer is a routing rule's AI answer about one item, kept on the item
// (internal/factory/route.Answer is the same shape; route converts).
type RouteAnswer struct {
	Yes   bool      `json:"yes"`
	Why   string    `json:"why"`
	Model string    `json:"model,omitempty"`
	Key   string    `json:"key"`
	At    time.Time `json:"at"`
	// USD is what asking cost, when the model said (answers kept before
	// it was recorded have none).
	USD float64 `json:"usd,omitempty"`
}

// Kind is what a floor item is. It is a string and open: an issue, a pull
// request, a red CI run, a chore, a standing order's firing, work a chat split
// off. A new kind needs no edit here.
type Kind string

const (
	KindIssue Kind = "issue"
	KindPR    Kind = "pr"
	KindCI    Kind = "ci"
	KindChore Kind = "chore"
)

// Tier is how far the item's author is trusted. A stranger's words may be
// drafted on, never shipped on, without a person.
type Tier string

const (
	TierOwner    Tier = "owner"
	TierCollab   Tier = "collaborator"
	TierStranger Tier = "stranger"
)

// Origin is where the item came from.
type Origin string

const (
	OriginForge    Origin = "github"
	OriginTerminal Origin = "terminal"
	OriginChat     Origin = "chat"
)

// State is the item's place on the floor. The floor groups by it.
type State string

const (
	StateNew       State = "new"
	StateQueued    State = "queued"
	StateRunning   State = "running"
	StateNeedsYou  State = "needs you"
	StateLanded    State = "landed"
	StateShipped   State = "shipped"
	StateDismissed State = "dismissed"
)

// Gate is the old `ask me at` word (plan, ship, none), READ AND NEVER
// WRITTEN: an approve step ([StageGate], [Approve]) is where a person sits in a
// run now. An item or a recipe written with a gate is read into approve steps
// ([MigrateGates], [ApproveForGate]): plan is an approve after plan, ship an
// approve before the result (before the first post step, else last), none is
// no approve at all.
type Gate string

const (
	GatePlan Gate = "plan"
	GateShip Gate = "ship"
	GateNone Gate = "none"
)

// StageKind is what runs a stage. There are four and there will not be a fifth:
// a conversation, a command, a person, a write to a source.
type StageKind string

const (
	StageChat  StageKind = "chat"  // a conversation with its crew and its nested tasks
	StageCheck StageKind = "check" // a deterministic command; no model
	StageGate  StageKind = "gate"  // a person: yes, no, or words as the stage's result
	StagePost  StageKind = "post"  // a source write, consent-gated
	// StageAgentField runs an AgentField reasoner (Stage.Target) as this
	// step: the run's executions fold under it ([AgentFieldRun.Stages]).
	StageAgentField StageKind = "agentfield"
)

// CanWrite reports whether a stage can change files or write to the source.
// Only approval gates cannot write; empty and unknown kinds fail closed.
func (s Stage) CanWrite() bool { return s.Kind != StageGate }

// Stage is one sentence the factory runs at its place in the recipe. The
// fields after Ask are the whole of what is structured about it. When is how
// a recipe adapts without anyone touching it: a stage with a condition is
// skipped, dim, with its reason, on an item the condition does not fit.
type Stage struct {
	// Label is an optional display name; Name remains the step identity.
	Label string `json:",omitempty"`
	// Parent and Group place a step of an AgentField run in its tree
	// (AgentFieldRun): Parent is the name of the step that called it, ""
	// for a top-level step, and steps sharing a Group ran at the same time.
	// Both are "" on every step this factory runs itself.
	Parent string `json:",omitempty"`
	Group  string `json:",omitempty"`
	// GroupLabel names a group of steps that ran at once in a person's words:
	// the words its members' labels share ("Investigate"), "" when none.
	GroupLabel string `json:",omitempty"`
	// Target and Input are an agentfield step's reasoner ("<node>.<reasoner>")
	// and its input, each value a string with the job's {placeholders}
	// ([AgentFieldInput]); nil Input sends the default mapping. Only an
	// agentfield step carries them.
	Target string            `json:",omitempty"`
	Input  map[string]string `json:",omitempty"`
	Name   string            // plan · write · test · review · neaten · security · proof
	Kind   StageKind         // chat unless said otherwise
	Ask    string            // the sentence as typed; the brief is compiled from it
	When   string            // "" or always · thin · large · touches auth · has ui
	Effort string            // "" (the knee) · cheap · strong — the crew's one word
	// Model is the model a person picked for this stage on this job, "" for
	// the job's own (Item.Model) or the factory's default. Only a
	// conversation stage carries one; a check and an approval run no model.
	Model string `json:",omitempty"`
	// PipelineModel is the model the pipeline file pins for this step
	// (`model:`), a rung below the person's picks ([StepModel]). Only a
	// conversation stage carries one.
	PipelineModel string `json:",omitempty"`
	Fanout        string // one · per-file · per-finding · per-claim
	Until         string // done · clean · green · proven · no new failures (Test)
	Max           int    // rounds before it stops and asks; 0 means one
	// Who is who an approve step waits on ([ApproverWord]): "" the job's
	// person, "@handle" a named person, operator any of the factory's
	// operators. Only an approve step carries one.
	Who string `json:",omitempty"`
	// WhoPaths are per-path approvers on an approve step: when the job's
	// files touch a path, the most specific matching path's approver is who
	// the step waits on, and Who is the default ([StageApprover]). Each who is
	// an [ApproverWord]. Only an approve step carries them.
	WhoPaths []PathApprover `json:",omitempty"`
	// Pass is who may pass an approve step ([PassWord]): "" (as manager, for
	// every pipeline written before it), person, manager, or `manager when
	// <condition>`. Only an approve step carries one ([PassOf]).
	Pass string `json:",omitempty"`
	// OldGate and OldGateWhen are a stage's gate as a file or a document
	// written before approve steps said it (`gate plan when large`). They are
	// read, turned into approve steps ([ExpandGates]) and never written.
	OldGate     Gate     `json:"Gate,omitempty"`
	OldGateWhen string   `json:"GateWhen,omitempty"`
	Proof       []string // what this stage must show
	On          bool     // an item may switch a banked stage off
	// Why is one line saying why this stage is here, or changed, for this
	// item; "" for the recipe's own stage.
	Why string
	// By is who put the stage here or last changed it: `recipe`, `manager`,
	// `plan` or `you` ([ByRecipe] and its siblings). "" is the recipe.
	By string
	// Fixed says the recipe file binds this stage: its line ends `· fixed`
	// or its section's heading does. NO ONE CHANGES A FIXED STAGE'S ASK,
	// THINKING OR LOOP, OR SWITCHES IT OFF: not the manager, not plan, not
	// the person ([Edit], [FixedRefusal]). It may be switched on. The law
	// changes only by changing the file. Missing reads false.
	Fixed bool `json:",omitempty"`
}

// Recipe is what a product banked: stages in order, per kind of item, and the
// policy every proof must show. Stages is the list for an issue and the
// fallback for a kind ByKind does not name. Habits are the banked sentences
// the recipe file keeps under `## habits` (recipefile.go), which a [Repo]
// carries as its own Habits once loaded.
type Recipe struct {
	DefaultBudget float64
	// Source and Problems keep the pipeline read visible on every surface.
	Source   string
	Problems []string
	Stages   []Stage
	ByKind   map[Kind][]Stage
	Policy   []string
	Habits   []string
	// Adapt is how much the plan stage may change an item's stages, per kind.
	// A kind it does not name is [AdaptFree]; read it through [Recipe.AdaptFor].
	Adapt map[Kind]AdaptMode
	// Merge is the pipeline's `merge:` settings; the zero value is auto-merge
	// off and the forge's own choice of method.
	Merge MergePolicy
}

// For is the stage list a kind runs.
func (r Recipe) For(k Kind) []Stage {
	if s, ok := r.ByKind[k]; ok && len(s) > 0 {
		return s
	}
	return r.Stages
}

// Named is the steps the pipeline called name runs, as a person picks it on
// start (factory.job_start {pipeline}) or a routing rule names it: the issue
// pipeline as the runner reads it (its fallback included), any other only
// when the file lists it, and nil when it does not.
func (r Recipe) Named(name string) []Stage {
	if name == string(KindIssue) {
		return r.For(KindIssue)
	}
	return r.ByKind[Kind(name)]
}

// Triage is the cheap read made on arrival (internal/factory/triage): dim
// facts a person reads. Intake uses size, cost and the explicitly judged
// ask-first sentences only when the repository opts into automatic starts.
type Triage struct {
	Type string // bug · feat · chore · question · review
	Size string // S · M · L
	// SizeFrom says where Size came from: [SizeFromRead], [SizeFromDiff],
	// [SizeFromChat], or "" when nobody recorded it. A document written before
	// this field existed decodes to "" and its size is UNKNOWN, not a guess to
	// be trusted: [ShownSize] draws nothing for it.
	SizeFrom  string `json:",omitempty"`
	Area      string
	Readiness int // 0..100, from older reads only; see [Triage.Thin]
	// Rubric is how complex the job is ([Rubric]), from the read or from
	// Look closer, and nil when nobody scored it. A model never writes a
	// price: an older document's model-written estimate is not read.
	Rubric *Rubric `json:",omitempty"`
	DupOf  int
	// Risk is what the work touches that a person would want to know before it
	// runs, in short phrases: `touches money`, `touches auth`, `has ui`,
	// `migration`. Empty is "nothing said", never "safe".
	Risk      []string
	Read      string // one sentence
	Questions []string
	// Dup is the issue or pull request this item may repeat, as the read wrote
	// it (`#950`, `acme/api#12`), and "" when it named none.
	Dup string
	// Priority is the read's guess at what to take first: 1 first to 5 later,
	// and 0 when nobody said.
	Priority int
	// Reason is the priority's why in at most five words, drawn dim at the
	// right of a row while the floor is ordered `first`.
	Reason string
	// TriagedAt is when the read was made, and stays set on a read that could
	// not be understood, so ONE ITEM IS NEVER TRIAGED TWICE. Zero is never.
	TriagedAt time.Time
	// StartJudged distinguishes a complete policy read from an omitted answer.
	StartJudged  bool     `json:",omitempty"`
	StartMatched []string `json:",omitempty"`
	StartPaths   []string `json:",omitempty"`
	StartRules   []string `json:",omitempty"`
}

// Where a [Triage.Size] came from. Only the first two are ever shown; a chat
// model's guess is kept so the read can replace it, and is drawn as nothing.
const (
	SizeFromRead = "read" // the model's completed read of the item
	SizeFromDiff = "diff" // a forge's measured changed-line count
	SizeFromChat = "chat" // the chat model's guess when it added the item
)

// UnmarshalJSON reads a triage document, including one written before Risk
// was a list.
//
// AN OLD DOCUMENT MUST NOT EMPTY THE FLOOR. Risk used to be one level word
// (`low`, `mid`, `high`) and every item on disk carries it, if only as "".
// Decoding that string into a list would fail the whole document, and the
// store skips a document it cannot read, so every row written before this
// field changed shape would vanish. A string is read as no risk said: the old
// level is not a phrase about what the work touches.
func (t *Triage) UnmarshalJSON(data []byte) error {
	type plain Triage
	var raw struct {
		plain
		Risk json.RawMessage
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*t = Triage(raw.plain)
	t.Risk = nil
	if r := bytes.TrimSpace(raw.Risk); len(r) > 0 && r[0] == '[' {
		var list []string
		if err := json.Unmarshal(r, &list); err != nil {
			return err
		}
		t.Risk = list
	}
	return nil
}

// Repo is a connected repository and the product team that owns it. A
// product owns many repos, one recipe and one policy; a repo may carry
// exceptions. An item may span several repos, which are its places.
type Repo struct {
	Name   string
	Team   string // the product team
	Areas  []string
	Habits []string // banked sentences
	Recipe Recipe
	CIRed  bool
	Hue    int
	// Watched says the repository is on the watched list the floor keeps
	// ([RepoSwitch]): the poll reads it and the factory works on its jobs.
	// The factory's queue stamps it; a floor read straight off the items
	// does not know it and leaves it false.
	Watched bool
}

// PhaseState is a stage's state inside a running stream.
type PhaseState string

const (
	PhasePending PhaseState = "pending"
	PhaseRunning PhaseState = "running"
	PhaseDone    PhaseState = "done"
	PhaseSkipped PhaseState = "skipped"
	PhaseFailed  PhaseState = "failed"
	PhaseWaiting PhaseState = "waiting"
)

// Phase is one stage as it runs: its state, what round it is on, how many
// tasks it fanned out into.
type Phase struct {
	// RoundCosts holds cumulative dollars for every logical round in this run.
	RoundCosts map[int]float64 `json:",omitempty"`
	// RoundModelCosts is each round's dollars by the model that answered the
	// priced call ([Phase.AddRoundModelSpend]), cumulative like RoundCosts. A
	// round's models can sum to less than its receipt: spend whose answering
	// model is not known is in the receipt only. Absent on a step recorded
	// before it was kept.
	RoundModelCosts map[int]map[string]float64 `json:",omitempty"`
	Name            string
	Kind            StageKind
	State           PhaseState
	SkipReason      string `json:",omitempty"`
	Note            string
	Round           int
	// RoundLimit is the effective limit, including explicit user extensions.
	// Persist it before a round starts so reopening cannot revoke that grant.
	RoundLimit int `json:",omitempty"`
	// RetryModel is the approved model for this step's quoted retry.
	RetryModel string `json:",omitempty"`
	// BeforeSendBack restores claims that a partial prove report replaced.
	BeforeSendBack *ProofSnapshot    `json:",omitempty"`
	Verification   *StepVerification `json:",omitempty"`
	Tasks          int

	// Copies is how far the step's fanned-out copies have got ([StepCopies]);
	// nil when it handed out none.
	Copies *StepCopies `json:",omitempty"`
	// Checks is the verification checks the step ran and saw end in its
	// latest round ([StepChecks]); nil before any ended.
	Checks *StepChecks `json:",omitempty"`

	Left time.Duration
	// Chat and Handle name the stage's conversation when the stage is one:
	// the room a person walks into from the phase strip.
	Chat   string
	Handle string
	// Carry is what happened while the step was paused that its chat is told
	// when it carries on in the same conversation: the answer to the question
	// a pause cut short (internal/factory/run's inbox.go). Taken by the round
	// that resumes the step.
	Carry []string `json:",omitempty"`
	// Result is what the step's last round reported (its plan edit left
	// out, its output cut at [ResultOutputMost]), kept so a run revived
	// after a restart still hands the steps after it what came before.
	Result *StageResult `json:",omitempty"`
	// At is when the phase ended, done, skipped or failed. Zero while it has not
	// ended, and again once it is sent back to run. The wire's step.at is
	// this instant.
	At time.Time `json:",omitempty"`
	// Started is when the phase's latest round began: set as a round starts
	// in a fresh chat, kept when a round carries on in the chat a pause cut
	// short, and zero again once the phase is pending. The wire's
	// step.started_at is this instant; a phase recorded before it existed has
	// none.
	Started time.Time `json:",omitempty"`
	// Rounds is one line per finished try, oldest first, bounded to the
	// step's max. The last Result stays; these lines are what each try did.
	Rounds []RoundLine `json:",omitempty"`
	// Failure is set while this step is the one that errored. A later round
	// of the same step clears it, and clears the job's failure for this
	// step. The record keeps the incident.
	Failure *Failure `json:",omitempty"`
	// Accepted is the accept door's record of this step taken as it stands
	// ([AcceptStep]): THE ONLY ACCEPTANCE. Notes saying so are display; a
	// step's model writes its notes. Nil once the step waits or runs again.
	Accepted *StepAcceptance `json:",omitempty"`
	// Passed is who passed an approve step, once it is done ([StampPassed]);
	// nil on every other step, and again once the step waits or is sent back.
	Passed *Passed `json:",omitempty"`
	// Task is set on the phase of an extra task (task.go): its instructions
	// and who gave them. Nil on every step of the pipeline.
	Task *JobTaskRequest `json:",omitempty"`
}

// ResultOutputMost is how much of a step's output [Phase.Result] keeps, in
// bytes.
const ResultOutputMost = 16 << 10

// LogLine is one line of a stream's grain: a thought, a shell call, a test,
// a write, something said, a question, a failure, a success.
type LogLine struct {
	At    time.Time
	Glyph string
	Tone  string // thought · shell · test · write · said · ask · fail · ok
	Text  string
}

// Stream is an item on a bench.
type Stream struct {
	Phases   []Phase
	Cur      int
	Spent    float64
	Started  time.Time
	Ended    time.Time
	Activity []int // 0..7, oldest first
	Log      []LogLine
	Paused   bool
	// HeldBy and HeldSince are the person who held this queued job where it
	// is, and when ([MarkQueueHold]): a person's hold, apart from a
	// computer's lease. Kept only while that hold stands; a resume, a Start
	// now or any other hold clears them ([ClearQueueHold]).
	HeldBy    string    `json:",omitempty"`
	HeldSince time.Time `json:",omitzero"`
	Findings  int
	Bench     int
	Room      string // the item team's id, when known; its Traffic is this log
	// Models is this run's priced calls by the model that answered. A run
	// recorded before the field has none; that spend cannot be tied to a model.
	Models []ModelUse `json:",omitempty"`
	// AutoRepairs is how many times Auto sent this run's failing proof or
	// policy findings back to be repaired before its first publication
	// ([BeginAutoRepair]); a new run starts again from none.
	AutoRepairs int `json:",omitempty"`
}

// ProofSnapshot holds the evidence under review when a prove round starts.
type ProofSnapshot struct {
	Proof, Policy []Claim
}

// Claim is one row of a proof sheet: what was claimed, whether it was shown,
// and the evidence in the claim's own medium.
type Claim struct {
	Text     string
	OK       bool
	Evidence string
	Medium   string // test · screenshot · transcript · benchmark · policy
	// Check is the exact command of the check a claim's evidence ran, when it
	// ran one, as [CheckCommand] writes it. It is what ties a failing claim to
	// a check the owner accepted ([CarryAccepted]); its text never does.
	Check string `json:",omitempty"`
	// Carried is where the factory carried this claim as accepted from
	// ([CarryAccepted]); zero for every other claim.
	Carried CarriedAcceptance `json:",omitzero"`
	// Round is the round of the step that reported this claim, from 1; zero
	// on a claim recorded before rounds were kept.
	Round int `json:",omitempty"`
	// CannotShow is, on a claim not shown, the step's reason this environment
	// cannot show it at all (a visual claim with no browser or display), ""
	// otherwise. It never passes the claim: a round whose every unshown claim
	// says so asks the person at once instead of spending another round
	// ([ProofStall]).
	CannotShow string `json:",omitempty"`
	// Files are the files the claim's evidence produced (a screenshot, a log,
	// a recording), whose bytes the job keeps by their ID ([ReadClaimFile]).
	// At most [ClaimFilesMost].
	Files []ClaimFile `json:",omitempty"`
}

// Pull-request states the factory records after it opens one. THE JOB'S OWN
// STATE STAYS shipped, which the wire calls done. These words ride on the
// pull request, so PR open and Merged need no new job state. Contract stays 2.
const (
	PROpen   = "open"
	PRMerged = "merged"
	PRClosed = "closed"
)

// PRReview is one review on a pull request the factory opened.
type PRReview struct {
	Body  string
	URL   string
	By    string
	State string
	At    time.Time
	// Association is GitHub's own word for the reviewer's standing on the
	// repository, and Untrusted says it carries no write access
	// ([PRFeedback.Untrusted]).
	Association string `json:",omitempty"`
	Untrusted   bool   `json:",omitempty"`
	// ID is the forge's id for the review, which its inline comments name
	// ([PRFeedback.ReviewID]); zero when not read.
	ID int64 `json:",omitempty"`
}

// PRChecks is how that pull request's check runs add up. A zero count is
// left off the wire: it is not a claim that nothing passed.
type PRChecks struct {
	Passed  int
	Failed  int
	Pending int
}

// PullRequest keeps the published work separate from the source issue, so
// reporting its receipt never changes the identity of the job being run.
// State, the merge, the reviews and the check summary are filled when a
// later poll reads the pull request again.
// PRReadProblem describes one incomplete section of an otherwise current PR read.
// Other sections stay useful. Detail is diagnostic data, never instructions.
type PRReadProblem struct {
	Area      string `json:"area"`
	Code      string `json:"code"`
	Summary   string `json:"summary"`
	Detail    string `json:"detail"`
	Retryable bool   `json:"retryable"`
}

// PRFeedback stores the semantic review cursor separately from display text.
type PRFeedback struct {
	ID       string
	Revision string
	Resolved bool
	// External is an automated notice from outside the review (a CLA bot's):
	// it is never review feedback to act on.
	External bool
	// Thread is GitHub's node id of the review thread an inline comment is
	// in, which resolving it names; CommentID the comment's own id; ReplyTo
	// the thread's first comment, the only one GitHub takes a reply on.
	Thread    string `json:",omitempty"`
	CommentID int64  `json:",omitempty"`
	ReplyTo   int64  `json:",omitempty"`
	// By is who wrote it and Association GitHub's own word for their standing
	// on the repository. Untrusted is anyone who is not its owner, a member
	// or a collaborator: THE JOB MAY ANSWER THEM, AND CHANGES CODE ON THEIR
	// WORD ONLY WHEN ITS PERSON SAYS SO. The text its manager and delegates
	// read marks each such item.
	By          string `json:",omitempty"`
	Association string `json:",omitempty"`
	Untrusted   bool   `json:",omitempty"`
	// ReviewID is the review an inline comment was left in, as GitHub names
	// it ([PRReview.ID]); zero for a conversation comment. A read fact: a
	// worker's report never sends it.
	ReviewID int64 `json:",omitempty"`
}

type PullRequest struct {
	FeedbackItems    []PRFeedback    `json:",omitempty"`
	FeedbackTracked  bool            `json:",omitempty"`
	Problems         []PRReadProblem `json:",omitempty"`
	ReadinessKey     string          `json:",omitempty"`
	ReadinessContext string          `json:",omitempty"`
	BaseSHA          string          `json:",omitempty"`
	Feedback         string          `json:",omitempty"`
	CheckRuns        []CheckRun      `json:",omitempty"`
	Conflict         bool
	Draft            bool
	Number           int
	URL              string
	CI               string
	State            string
	MergedBy         string
	MergedAt         time.Time
	ReviewDecision   string
	Reviews          []PRReview
	Required         int
	Checks           PRChecks
	// HeadSHA is the commit the pull request's branch points at, Mergeable
	// whether the forge says it can merge ([MergeableYes], [MergeableNo], or
	// "" while it has not worked that out), and ChecksRead and ReviewsRead
	// whether the last follow read those at all. [MergeGate] refuses on any
	// of them unknown: a fact nobody read is never a yes.
	HeadSHA     string `json:",omitempty"`
	Mergeable   string `json:",omitempty"`
	ChecksRead  bool   `json:",omitempty"`
	ReviewsRead bool   `json:",omitempty"`
	// NoWorkflows is what one read found: no workflow files on the head and
	// no statuses or check runs reported for it. NoChecksSince is the first
	// read on this head that found it, and NoChecks is the settled fact
	// ([SettleNoChecks]): the repository has no checks configured, which the
	// readiness gate counts as a stated condition rather than a failure.
	NoWorkflows   bool      `json:",omitempty"`
	NoChecksSince time.Time `json:",omitempty"`
	NoChecks      bool      `json:",omitempty"`
	// HeadBranch is the branch the pull request comes from, which a repair pushes
	// to: an older branch can leave it named apart from the job's own.
	HeadBranch string `json:",omitempty"`
	// BaseBranch is the branch the pull request asks to merge into. Its live
	// head, not BaseSHA (which the forge refreshes only on the next push), is
	// what Follow PR's base sync merges.
	BaseBranch string `json:",omitempty"`
	// Files is the pull request's change as GitHub lists it, read on the
	// commit FilesHead, at most [PRFilesMost] of FilesTotal. A FILE LIST IS
	// ONLY EVER ABOUT ITS OWN HEAD: a reader compares FilesHead with HeadSHA
	// and treats a list for another commit as unknown, never as the change
	// it is about to merge. No FilesHead is not read yet, never "changes
	// nothing"; a FilesHead with no files and no FilesTotal is a pull request
	// GitHub read twice as changing nothing on that head ([PRChangesNothing]).
	Files      []ChangedFile `json:",omitempty"`
	FilesTotal int           `json:",omitempty"`
	FilesHead  string        `json:",omitempty"`
	// Title is the pull request's title once a public act has edited it
	// ([ActKindEditPR]): a later push keeps it instead of putting the job's
	// own title back. Empty is a title nobody edited here.
	Title string `json:",omitempty"`
	// ForgeTitle is the pull request's title as the forge showed it at the
	// factory's last read of it, whoever wrote it. It is a read fact only:
	// nothing pushes it back, and Title alone says a public act edited it.
	// Empty is not read yet.
	ForgeTitle string `json:",omitempty"`
	// Body is the pull request's description once a public act has edited
	// it, the person's or the manager's: a later repair push leaves it as it
	// is instead of writing the proof over it. Empty is a description nobody
	// edited here.
	Body string `json:",omitempty"`
}

// PRFilesMost is how many of a pull request's files the factory keeps on the
// job. A change larger than that still says its whole size in FilesTotal.
const PRFilesMost = 300

// PRChangesNothing says pr was read on its head as a change of no files: an
// empty pull request (live e2e round 9, #315: a run whose work was already on
// the base branch opened one with 0 files and read as shipped). Unknown is
// never empty: a list never read, or read for another head, says nothing.
func PRChangesNothing(pr *PullRequest) bool {
	return pr != nil && pr.HeadSHA != "" && pr.FilesHead == pr.HeadSHA && pr.FilesTotal == 0 && len(pr.Files) == 0
}

// EmptyPRClosedWords is the plain note a job carries when the factory closed
// the empty pull request it opened, n its number.
func EmptyPRClosedWords(n int) string {
	return fmt.Sprintf("Nothing to change: pull request #%d changed no files, so it was closed.", n)
}

// EmptyPRComment is what the factory says on an empty pull request it opened
// as it closes it.
const EmptyPRComment = "Closing this pull request: it changes no files, so there is nothing to merge. The work it was opened for is already on the base branch."

// EmptyPRDetail is the state detail of a job whose pull request changes
// nothing: no Merge is offered.
const EmptyPRDetail = "Nothing to change: the pull request changed no files, so there is nothing to merge."

// Item is one row on the floor.
// QKindAskFirst is an intake question, before a run or any step exists.
const QKindAskFirst = "ask_first"

// CheckPassed and CheckAsked are what one of the factory's own checks found on
// a job ([RuleChecks]): nothing a rule guards, so the job went on by itself; or
// a rule that made it wait for a person.
const (
	CheckPassed = "passed"
	CheckAsked  = "asked"
)

// RuleChecks is what the factory's own two checks found on a job: its start
// rules, judged when the factory starts it on its own (a person's start judges
// nothing), and its change, judged against the protected paths when its run
// lands ([Item.RuleHold]). A client draws them on the job's two ◆ rows.
type RuleChecks struct {
	// Start is the start rules' finding; "" for a job a person started.
	Start string `json:",omitempty"`
	// Publish is the change's finding when the run landed, and PublishHead
	// the commit it was judged on: a later commit is another change. The wire
	// sends both as they are kept; a client takes the finding as the job's
	// only while PublishHead is still the job's head_commit.
	Publish     string `json:",omitempty"`
	PublishHead string `json:",omitempty"`
}

// SetStartCheck records the start rules' finding on it.
func (it *Item) SetStartCheck(found string) {
	if it.RuleChecks == nil {
		it.RuleChecks = &RuleChecks{}
	}
	it.RuleChecks.Start = found
}

// SetPublishCheck records the change's finding on it, judged on its head.
func (it *Item) SetPublishCheck(found string) {
	if it.RuleChecks == nil {
		it.RuleChecks = &RuleChecks{}
	}
	it.RuleChecks.Publish, it.RuleChecks.PublishHead = found, it.HeadCommit
}

const (
	QuoteHoldOverrun     = "quote_overrun"
	QuoteHoldUnconfirmed = "quote_unconfirmed"
)

// JobModelQuote keeps the approved retry or handoff allowance with its job.
type JobModelQuote struct {
	ID         string  `json:"id"`
	Model      string  `json:"model,omitempty"`
	USD        float64 `json:"approved_usd"`
	BeforeUSD  float64 `json:"before_usd"`
	ChargedUSD float64 `json:"charged_usd,omitempty"`
	Hold       string  `json:"hold,omitempty"`
}

// HostedRetry records the job and door totals at approval. Later model
// calls consume the allowance even when earlier work only appears on the job.
type HostedRetry struct {
	ID            string
	Spent, Billed float64
}

// RetryRoute reads the job's approval even after the retried step finishes.
// Handoff quotes have no retry model. Older hosted jobs marked only the phase.
func (it *Item) RetryRoute() (hosted, approved bool) {
	if it.HostedRetry != nil {
		return true, true
	}
	if it.ModelQuote != nil {
		return false, it.ModelQuote.Model != ""
	}
	if it.Stream != nil {
		for i := range it.Stream.Phases {
			if it.Stream.Phases[i].RetryModel != "" {
				return true, true
			}
		}
	}
	return false, false
}

type Item struct {
	// CreateMarker binds a recoverable HTTP create to the first job write.
	CreateMarker string `json:",omitempty"`
	// RunOn is an AgentField reasoner, "<node>.<reasoner>", that runs this job
	// instead of the factory's own steps. The job is filed, queued, started,
	// stopped and read exactly as any other; its steps are that run's
	// top-level calls (agentfield_run.go). Empty is an ordinary job.
	RunOn string `json:",omitempty"`
	// AgentField is the AgentField run behind a RunOn job, once dispatched.
	AgentField *AgentFieldRun `json:",omitempty"`
	// AgentFieldSteps are the AgentField runs behind the job's agentfield
	// steps, by step name, once each was dispatched. Unlike AgentField (a
	// RunOn job's whole run) each keeps its run's executions as its own
	// Stages and Phases, which fold under that step.
	AgentFieldSteps map[string]*AgentFieldRun `json:",omitempty"`
	// Group is the opaque label supplied when the job was made.
	Group string `json:",omitempty"`
	// Milestone is the milestone label supplied when the job was made.
	Milestone string `json:",omitempty"`
	// Context holds the person's reference attachments outside the description.
	Context []JobContext `json:",omitempty"`
	// PublishAnyway preserves the person decision without changing measured proof.
	PublishAnyway *Approval `json:",omitempty"`
	// GitHubIssueID pins the permanent issue identity, learned only by a direct read.
	GitHubIssueID int64 `json:",omitempty"`
	// SourceClosed distinguishes an automatic close from a person's Done.
	SourceClosed bool `json:",omitempty"`
	// PersonTouched survives edits being undone and prevents automatic reconciliation.
	PersonTouched bool `json:",omitempty"`

	// FromJob is the ended job whose request this person started afresh.
	FromJob int `json:",omitempty"`
	// SplitFrom is the job this job was split from, independent of run-as-new.
	SplitFrom int `json:",omitempty"`
	// SourceIssue is a reference only; it never gives this job a forge identity.
	SourceIssue string `json:",omitempty"`

	// WaitsOn are the jobs this one waits on, by number: a go-ahead starts it
	// only once every one of them has merged ([Merged]). A person's own start
	// never reads it.
	WaitsOn []int `json:",omitempty"`
	// PolicyRun is the id of the go-ahead allowance that started this job,
	// and PolicyGroup the group whose policy holds it ([GroupPolicy]); both ""
	// for a job no go-ahead started. Its spend counts against that allowance.
	PolicyRun   string `json:",omitempty"`
	PolicyGroup string `json:",omitempty"`
	// Blocked is why a go-ahead that covers this job has not started it yet;
	// nil when nothing covers it or it started.
	Blocked *JobBlocked `json:",omitempty"`

	// Followers are the people who follow this job, by normalised handle
	// (followers.go). Each person reads only whether they follow it.
	Followers []string `json:",omitempty"`

	// Autonomy is explicit on new jobs. Missing on older jobs means manual.
	Autonomy string      `json:",omitempty"`
	Manual   bool        `json:",omitempty"`
	Effort   string      `json:",omitempty"`
	FollowUp *PRFollowUp `json:",omitempty"`
	// SetupHeld keeps first-run imports in Backlog until a person starts them.
	SetupHeld bool `json:",omitempty"`
	// Job decisions belong to the binary; presentation derives from these facts.
	Priority    *JobPriority `json:",omitempty"`
	DismissedBy []string     `json:",omitempty"`
	DoneHow     string       `json:",omitempty"`
	// Rejection is the person's decision that ended this job at one of its
	// approvals, with their words ([Item.EndRejected]); nil for every other
	// ending. A rejected job is closed here (DoneHow closed_locally).
	Rejection *Rejection `json:",omitempty"`
	// Scout is the last Look closer on this job ([Scout]); nil is never.
	Scout    *Scout    `json:",omitempty"`
	DoneAt   time.Time `json:",omitempty"`
	Approval *Approval `json:",omitempty"`
	// Passing is who is passing the approve step the job waits at, set by the
	// door that answers it just before the answer goes in and moved onto the
	// step's phase by the write that passes it ([StampPassed]).
	Passing *Passed `json:",omitempty"`
	// PassJudge is the manager's reading of the condition of a `manager when`
	// approve step the job waits at ([PassJudged]); stale once its key no
	// longer names the waiting approval.
	PassJudge *PassJudgement `json:",omitempty"`
	// Overrides are the failing checks the person told Auto to carry on past
	// ([OverrideFindings]): each names the finding, who said so and when. A
	// finding not listed here still pauses Auto. A new run clears them with
	// its checks ([Item.ResetChecks]). Nil is none.
	Overrides []CheckOverride `json:",omitempty"`
	// MergeOfferedAt is when the job's manager last offered the person the
	// merge of its open pull request again ([OfferMerge]), so the job page
	// shows its Merge card anew; zero is never re-offered.
	MergeOfferedAt time.Time `json:",omitzero"`
	// PersonStopped survives state resets, expiry of Undo and engine restarts.
	// Only an explicit person control may clear it.
	PersonStopped *bool     `json:",omitempty"`
	StopUndo      *StopUndo `json:",omitempty"`

	// BriefSeen is the Brief revision each person last saw, by normalised
	// handle (brief_seen.go). It is private to each person: it never crosses
	// in a job, only as the caller's own brief_seen.
	BriefSeen map[string]int `json:",omitempty"`

	// MergePolicy is the pipeline's merge settings as they stood when the
	// proof was approved: approving publishes, and the approval says whether
	// the pull request it opens may merge on its own. nil is auto-merge off.
	MergePolicy *MergePolicy `json:",omitempty"`
	// Merging is a merge on its way, from Merge (or the pipeline's
	// auto-merge) until the runner reports what the forge did.
	Merging *MergeRun `json:",omitempty"`

	// Owners is derived from default-branch CODEOWNERS for the wire and fixture.
	Owners  []string `json:",omitempty"`
	ID      int
	Repo    string   // the repo it arrived on
	Product string   // the product team that owns it
	Places  []string // every repo it touches; Repo alone until the plan says more
	Num     int
	Kind    Kind
	Title   string
	Body    string
	Author  string
	Tier    Tier
	Origin  Origin
	// AuthorAccount is the author's outside account as the source verified
	// the sender, "<provider>:<account>" (slack:T061EG9R6:U061F7AUR), so a
	// member's confirmed [IdentityLink] can name them. Empty for every other
	// job and for a job filed before the factory recorded it.
	AuthorAccount string `json:",omitempty"`
	// SourceThread is the conversation on the source the job's words were
	// said in, "<provider>:<workspace>:<channel>:<thread>" (one Slack thread),
	// so two members who each posted there are seen working together
	// ([CollaborationAmong]). Empty for every other job.
	SourceThread string `json:",omitempty"`
	// SourceRef is the item's own key on a source that is not the forge it is
	// published to, such as `jira:ENG-142` or `inbox:sentry/8812`. It is how a
	// second delivery of the same outside item finds the job it already made,
	// and empty for an item the forge itself reported (docs/design/factory-general).
	SourceRef string `json:",omitempty"`
	// JiraJQLMatched are the routing rules' JQL queries the factory's Jira
	// read found this job's ticket with, each as [JiraJQLKey] spells it. The
	// read records them, so a rule routing by a query decides on the job
	// alone; a ticket's own words and labels never set them, and a job read
	// before rules routed by a query has none.
	JiraJQLMatched []string `json:",omitempty"`
	// Route is the name of the routing rule that decided this item's repository,
	// pipeline, priority and start ([route.Rule]), empty when none matched.
	Route string `json:",omitempty"`
	// RouteRefused is the sentence of the routing rule that matched this item
	// and could not be applied, because the repository it sends the item to
	// lists no pipeline of the name the rule gives ("routing rule docs:
	// acme/api has no pipeline docs"). It is kept so the activity row that
	// says so is written once, not once a pass, and cleared when a rule
	// applies. Empty is nothing refused.
	RouteRefused string `json:",omitempty"`
	// TeamRequest is the request a routing rule's `team` sent this item as,
	// into that team's intake; nil when none was. It is kept so a ticket is
	// sent once, however many passes read it.
	TeamRequest *TeamRequested `json:",omitempty"`
	// RepoSetBy is the handle of the person who gave this job its repository
	// (factory.job_set_repo), empty when its source or a rule did. A PERSON'S
	// REPOSITORY WINS over a routing rule's, as a person's priority mark wins
	// over a rule's priority: the rule still decides the pipeline, priority
	// and start, on the person's repository.
	RepoSetBy string `json:",omitempty"`
	// Judged is each routing rule's AI answer about this item, by rule name
	// ([route.Answer]), kept so a question is asked once per version of the
	// item's words. nil is never judged.
	Judged  map[string]RouteAnswer `json:",omitempty"`
	Synced  bool
	Created time.Time
	Changed time.Time
	State   State

	// ChangeBase pins the comparison before the first round so commits made by
	// later rounds do not disappear from the reported change.
	ChangeBase string  `json:",omitempty"`
	Change     *Change `json:",omitempty"`
	Draft      bool    `json:",omitempty"`
	// WorktreeMachine keeps resumed runs and publishing beside the files the
	// first worker made, even after its lease expires or the factory restarts.
	WorktreeMachine string `json:",omitempty"`
	// ReportReceipts are service-owned acknowledgments for retained worker results.
	// They commit with the item so a lost recovery reply never charges twice.
	ReportReceipts []WorkerReportReceipt `json:",omitempty"`
	// ReportRetryAt is a person's explicit retry grant, never an automatic loop.
	ReportRetryAt time.Time `json:",omitzero"`
	// Publishing lasts from recorded approval until the publisher reports its
	// outcome, so the surface cannot say shipped before the pull request exists.
	Publishing    bool        `json:",omitempty"`
	HeadCommit    string      `json:",omitempty"`
	PublishStatus *Publishing `json:",omitempty"`
	Triage        Triage
	Stages        []Stage // the item's copy of the recipe, toggled
	StopAfterStep bool
	Cap           float64
	// CapChosen says Cap is a budget a person chose when the job was made,
	// never a default its start took, so it can equal the default and still
	// be kept when the job's rules are read after the clone (run.settledCap).
	CapChosen  bool           `json:",omitempty"`
	ModelQuote *JobModelQuote `json:",omitempty"`
	// HostedRetry survives a cancelled proof or a rebuilt stream. A direct
	// approval already leaves its ModelQuote on the job.
	HostedRetry *HostedRetry `json:",omitempty"`
	// MeterRun advances only when Bring back clears the job's spending.
	MeterRun int `json:",omitempty"`
	// RunnerTime is the wall time runners held the job, per machine
	// ([AddRunnerTime]); absent for a job no hold of has ended since the
	// factory began recording it.
	RunnerTime []RunnerTime `json:",omitempty"`
	// ScheduledStart is a person's start of this Backlog job made in
	// advance ([ScheduledStart]); nil when none waits.
	ScheduledStart *ScheduledStart `json:",omitempty"`

	// Assignee is the forge's person; Taker and Starter keep the person who
	// took or started otherwise unassigned work. Author is never ownership:
	// opening an issue must not volunteer the reporter's machines or money.
	Assignee string `json:",omitempty"`
	Starter  string `json:",omitempty"`
	Taker    string `json:",omitempty"`

	// StartedBy is the job's latest start ([JobStart]); nil before one.
	StartedBy *JobStart `json:",omitempty"`

	// SourceAssignees is the set of logins the forge listed as assignees at
	// the last read: a FACT about the forge, never the execution owner. nil
	// means never read (or the forge did not say); non-nil and empty means the
	// forge said nobody is assigned, and that survives a round trip through
	// the store. Sorted, lowercase, without duplicates ([NormalizeSourceAssignees]).
	// Nothing derives Person() from it: two assignees are not one owner.
	SourceAssignees []string `json:",omitzero"`
	// OldGate is the item's `ask me at` from before approve steps, read
	// into its stages when the item is ([Item.UnmarshalJSON]) and never
	// written: "" on every item in memory.
	OldGate  Gate `json:"Gate,omitempty"`
	Stream   *Stream
	Question string
	// QKind is why the item is waiting: approve, cap, scope, step, ask_first
	// or out_of_attempts. The wire's needs_you.kind is derived from this.
	QKind string
	// PausedRecoveryQuestion is the identity or revision of the decision a
	// person dismissed. LastRecoveryResume acknowledges its chat continuation.
	PausedRecoveryQuestion string `json:",omitempty"`
	LastRecoveryResume     string `json:",omitempty"`
	// AskedFirstReason keeps the matched rule visible after the question is answered.
	AskedFirstReason string `json:",omitempty"`
	// RuleChecks is what the factory's own two checks found on the job
	// ([RuleChecks]); nil before either was judged.
	RuleChecks *RuleChecks `json:",omitempty"`
	// House is the factory's own rules ([HouseRules]) as they stood when the
	// job was last queued. They travel WITH THE JOB, so a runner on another
	// machine follows the rules of the factory that handed it the work, not
	// whatever its own machine keeps. Nil before a job is first queued.
	House *HouseRules `json:",omitempty"`
	// PipelineCopy is the factory's own copy of the repository's pipeline
	// file ([PipelineCopy]) the job runs, when its file was decided as one
	// ([Item.DecidePipeline]): ITS STEPS AND RULES ARE THAT FILE'S, not
	// main's. It travels with the job as House does, so a runner on another
	// machine reads the same file. Nil when the job runs main's file (or the
	// built-in steps), or its file is not decided yet.
	PipelineCopy *PipelineCopy `json:",omitempty"`
	// PipelineDecided says the job's pipeline file was decided, once, for its
	// life ([Item.DecidePipeline]): PipelineCopy, or MAIN'S FILE ALONE when
	// that is nil, never whatever copy the factory keeps later. False before
	// its first launch (or intake's stamp), and again after Bring back.
	PipelineDecided  bool   `json:",omitempty"`
	SelectedPipeline string `json:",omitempty"`
	// BranchPrefix is how the job's new branch starts ("fx/"): its
	// repository's prefix as the operator had set it when the job first
	// started ([RepoBranchPrefix]), stamped once and kept, so a prefix changed
	// later never renames a job's branch. Empty is the default (the person's
	// handle, or factory/). A job that already has a branch keeps it.
	BranchPrefix string `json:",omitempty"`
	// StartRules are the ask-first and never lines (never kept as an alias of
	// a protected path) the job was started under
	// (the repository's and the factory's), so the approval after its plan can
	// be checked against the files the plan names. Nil before it was started.
	StartRules *StartRules `json:",omitempty"`
	// RuleHold is why the approval after the plan is not routine: the rule the
	// plan's files matched and the file (`protected · auth/ ·
	// auth/login.go`). Auto never passes an approval that carries one. Empty
	// once that approval is answered, and before any plan.
	RuleHold string `json:",omitempty"`
	// Ask is the person's own words when the job did not start from a GitHub
	// issue. A GitHub issue keeps that on the wire and leaves Ask empty.
	Ask *JobAsk `json:",omitempty"`
	// Failure is a step that errored. Nil means the job has not failed.
	// It is not a question.
	Failure *Failure `json:",omitempty"`
	// Recovery is the service-owned, bounded retry of an interrupted step.
	Recovery *StepRecovery `json:",omitempty"`
	// PublishError is the first line of a publish that failed. The job stays
	// landed so the approval already recorded can retry. Empty means none.
	PublishError string `json:",omitempty"`
	Proof        []Claim
	Policy       []Claim
	Marked       bool
	// OverLimit is a person's Start now on a job that waits in the queue: the
	// job may take ONE slot above its computer's Jobs at once, so it starts
	// without waiting for another job to finish. It is spent when a worker
	// takes the job, so a job that goes back to the queue waits like any other.
	OverLimit bool `json:",omitempty"`
	Labels    []string
	Checks    string
	Diff      string
	// Asking is the question a step of the run put to the manager and that
	// is not answered yet (the inbox, internal/factory/run's inbox.go): with
	// the manager while it reads it, with the person once the manager sent it
	// on. It is kept on the item so a question sent to the person outlives a
	// pause and a restart; nil is none.
	Asking *Asked
	// NeedsAt is when the job's current wait on a person began (the job reads
	// needs_you), from the store's write that began it ([NoteWait]): the clock
	// [NeedsSince] reads for a wait with no clock of its own, such as a start
	// held for approval, a take-over, an AgentField run's approval, a Stop
	// undone, a failed merge or a pull request's review. Zero while the job
	// waits on nobody.
	NeedsAt time.Time `json:",omitzero"`
	// Wait is what the job waits on, and Offers the actions the service takes
	// on it now. The store sets both on every write ([SettleWait]); nothing
	// else writes them.
	Wait   *Wait   `json:",omitempty"`
	Offers []Offer `json:",omitempty"`
	// Stall is the watchdog's record of a wait that went wrong and what it
	// did about it ([Stall]). The store drops it when the job moves on.
	Stall *Stall `json:",omitempty"`
	// Acts are the public acts on the job's pull request ([PublicAct]): those
	// that wait for the person's yes, those the service is carrying out, and
	// the last few that are over.
	Acts []PublicAct `json:",omitempty"`
	// Handoff is the main agent's hold on the stop the job is on, and its
	// count of the rounds it has given ([Handoff]). The store keeps it with
	// the wait ([SettleWait]); the service gives the turn and ends it.
	Handoff *Handoff `json:",omitempty"`
	// ManagerAnswer confirms the last durable decision independently of lease delivery.
	ManagerAnswer *ManagerAnswer `json:",omitempty"`
	// Briefs are the job's brief versions ([BriefVersion]), oldest first, at
	// most [BriefKeep]; nil before the first is written. BriefWriting is the
	// next version on its way, or the last write that failed.
	Briefs       []BriefVersion `json:",omitempty"`
	BriefWriting *BriefWriting  `json:",omitempty"`
	// Adapted is what was changed about the item's stages, one line each in
	// the order it changed them, each starting with who changed them
	// (`manager set review: …`, `plan added arch`), `why: …` last: the record
	// [Edit] writes and the surface draws under the stages line
	// ([AdaptedLine]).
	Adapted []string
	// Notes are sentences a person settled on in the item's own conversation
	// for the stages to read (session's `factory_item`), oldest first. They
	// are kept on the item now; THE STAGES' BRIEFS WILL CARRY THEM WHEN THE
	// RUNNER LANDS, and until then nothing reads them but the item's own
	// conversation and its page.
	Notes []string
	// Model is the model this job's steps run on, as a person chose it for
	// this job; "" is the factory's default. Every step reads it when it
	// starts, and a change reaches a step already running at its next turn
	// (run's SetModel), as a conversation's model does.
	Model           string `json:",omitempty"`
	AutomaticModels *bool  `json:",omitempty"`
	// FactoryModel is the factory's default model ([Spending.DefaultModel])
	// as it stood when the job was last queued, "" for none. It travels with
	// the job as House does, so a runner on another machine opens a step that
	// names no model, on a job that names none, on the factory's choice.
	FactoryModel string `json:",omitempty"`
	// Talk is the item's own conversation, by its session file: the one `T`
	// opens on the floor ([Seam.Talk]). "" IS NONE, which is every item until
	// a person asks for one — the conversation is never made by default.
	Talk string
	// SpentBefore holds spending from runs whose work was cleared.
	SpentBefore float64 `json:",omitempty"`
	// NodeSpent is what the reasoner nodes (SWE-AF, PR-AF) spent on this job
	// through the organization's model door, as the door's Factory ledger
	// billed it: a whole-life figure the runner copies from the server, never
	// added to, so reading it again cannot count money twice. A run clearing
	// leaves it alone.
	NodeSpent float64 `json:",omitempty"`
	// SpentCleared is what the job had spent when a Bring back made it fresh
	// ([ForgetJobSpend]). The money was spent, so the factory's spending
	// totals still count it ([SpentIn]); the job's own total and its budget
	// start again from nothing and never read it.
	SpentCleared float64 `json:",omitempty"`
	// ChatSpent is what Talk spent while the job had no run: the job's chat
	// before its first Start, in dollars. A JOB'S CHAT SPENDS FROM THE JOB'S
	// BUDGET, and with no run there is no
	// Stream to hold it; the next start carries it into the run's Spent and
	// zeroes it (run's freshStream). A job with a stream books its chat's
	// spend there instead ([AddChatSpend]), so [JobSpent] reads one figure.
	ChatSpent float64 `json:",omitempty"`
	// MemorySpent is the memory portion already included in the job total.
	MemorySpent float64 `json:",omitempty"`
	// ChatModels is the model split of ChatSpent. The next start carries it
	// onto the run with the dollars and clears it (run's freshStream).
	ChatModels []ModelUse `json:",omitempty"`
	// Thread is replicated from the worker so every machine reads the same
	// conversation. AnsweredQuestions keeps asks after the open gate clears.
	Thread            []Message  `json:",omitempty"`
	AnsweredQuestions []Question `json:",omitempty"`
	// StepMessages are a person's messages to the job's running steps
	// ([StepMessage]), kept until the step's runner hears them.
	StepMessages []StepMessage `json:",omitempty"`
	// Heard is the instant of the last thing the person typed into Talk that
	// the runner has taken: as the brief before a run (into Notes), as the
	// steer during one, or as the answer to a question it asked. Zero is
	// nothing taken yet, so a first run reads the whole conversation.
	Heard time.Time

	// URL is the item's page on its source (an issue's or pull request's
	// html_url), and "" for work that was never on one, which is how the
	// floor's `g` knows there is nowhere to open.
	URL string
	// Comments are the last few things said on the item, oldest first, as its
	// source keeps them (internal/factory/github reads the last three). NIL IS
	// NOT READ YET and an empty list is read and nothing said: a busy
	// repository's first read folds its items before their comments.
	Comments []Comment
	// CommentReads is what the job's manager did with each new comment, the
	// newest [CommentReadsMost] ([ReadComments]). CommentsSeen is the ids of
	// the comments it has considered: NIL IS NOT READ YET, and the first read
	// takes every comment already there as the issue's own context.
	CommentReads []CommentRead `json:",omitempty"`
	CommentsSeen []string      `json:",omitzero"`
	// Files are a pull request's changed files, the most changed first, at
	// most twenty; nil for anything that is not a pull request, or for one
	// whose files are not read yet (its Diff is then not read yet either).
	Files []FileChange
	// PlannedFiles is a CACHE of the paths the plan step's explicit Files
	// declaration named, kept for older builds reading the persisted item. It is not
	// the truth readers use: [PlanFilesOf] derives the list from the saved plan
	// result, so an old cache cannot outlive the plan it came from. Nil is
	// unknown, never "the previous plan's files".
	PlannedFiles []string `json:",omitempty"`
	// CheckRuns are the checks on a pull request's head, one per run. Checks
	// stays the one-word summary the row draws; these are what the page lists.
	CheckRuns []CheckRun
	// Base is the branch a pull request asks to merge into and Head the
	// branch it comes from, `owner:branch` when it comes from a fork; HeadSHA
	// is the head's commit when the source last read it. "" for anything that
	// is not a pull request, or one read before codeaf kept them. A step's
	// worktree is cut at the pull request's head (internal/factory/run's
	// workdir.go), and its brief names Base so `git diff` shows the change.
	Base    string `json:",omitempty"`
	Head    string `json:",omitempty"`
	HeadSHA string `json:",omitempty"`
	// PullRequest is the published receipt, kept separately from the source.
	PullRequest *PullRequest `json:",omitempty"`
	// Publish is the proof gate's next action, pr or comment, as measured by
	// the worker's worktree. Empty means the worker has not measured it yet.
	Publish string `json:",omitempty"`
	// CommentURL is the receipt for approved proof that needed no new commit.
	CommentURL string `json:",omitempty"`
	// FolderPR is the pull request a person opened from a finished folder
	// job's branch ([FolderOf], "Open a pull request"). It is a receipt and
	// nothing more: the job stays done, and nothing follows the pull request.
	FolderPR *PublishedPR `json:",omitempty"`

	// Activity is the item's own short history, oldest first: it arrived, it
	// changed upstream, it was read, a conversation was made, its stages
	// changed. At most [ActivityMost] are kept; the oldest go first.
	Activity []Event
}

// Person is who may run the item. The forge assignee takes precedence over
// local intent, and an explicit Take supersedes an earlier start.
func (it Item) Person() string {
	for _, handle := range []string{it.Assignee, it.Taker, it.Starter} {
		if handle = NormalizeHandle(handle); handle != "" {
			return handle
		}
	}
	return ""
}

// LocalRunnerHandle is the name a Personal (solo) factory's own runner attaches
// under while no forge is connected (serve's worker attach, on loopback only).
// IT IS NEVER A FORGE IDENTITY: it is used only while the factory has no GitHub
// token, so no write can ever reach GitHub under it, and a factory that later
// connects GitHub attaches its runner under the login instead. It keeps the
// record's handle shape (lowercase letters, digits and hyphens), which the
// factory's history refuses anything outside of. It exists because a folder
// job needs no GitHub at all, and a runner with no name to attach under left
// such a job waiting in the queue forever.
const LocalRunnerHandle = "this-computer"

// ServerRunnerHandle is the service identity of an organization's own server
// runner: the runner its operator registers with the server-runner access
// (not a person's sign-in), which may take any member's job and runs each one
// as the member who started it. THE DOUBLE DASH IS NO GITHUB LOGIN, and the
// server refuses it as a username, so no person can ever be it.
const ServerRunnerHandle = "org--runner"

// NormalizeHandle lets workers and stored ownership compare forge handles
// without treating display prefixes or case as a different person.
func NormalizeHandle(handle string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
}

// NormalizeSourceAssignees makes a forge's assignee list comparable: handles
// normalized, duplicates dropped, sorted; a blank entry makes the whole list
// unknown. nil stays nil (unknown) and a non-nil list stays non-nil even when
// empty (known none); the input is never modified.
func NormalizeSourceAssignees(logins []string) []string {
	if logins == nil {
		return nil
	}
	out := make([]string, 0, len(logins))
	for _, l := range logins {
		// A LOGIN-LESS ENTRY MAKES THE WHOLE LIST UNKNOWN: dropping it would
		// turn a response this reader does not understand into a proven
		// none, or a partial list into a sole owner.
		if l = NormalizeHandle(l); l == "" {
			return nil
		}
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	slices.Sort(out)
	return out
}

// SoleSourceAssignee is the one login a forge's assignee list names, and ""
// for none, for several and for unknown. Several assignees are not one owner,
// so no member is ever picked on their behalf.
func SoleSourceAssignee(logins []string) string {
	if n := NormalizeSourceAssignees(logins); len(n) == 1 {
		return n[0]
	}
	return ""
}

// SameSourceAssignees compares two lists as presence plus set: unknown equals
// only unknown, and known-empty differs from unknown.
func SameSourceAssignees(a, b []string) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	return slices.Equal(NormalizeSourceAssignees(a), NormalizeSourceAssignees(b))
}

// Comment is one thing said on an item, by its author's login.
type Comment struct {
	Author string
	Body   string
	At     time.Time
	// ID is GitHub's id for the comment and URL its page; both are "" on a
	// comment read before they were kept. The id is what a [CommentRead]
	// names, so a comment with none is never handled.
	ID  string `json:",omitempty"`
	URL string `json:",omitempty"`
	// Tier is the author's standing on the repository when the comment was
	// read; "" is not asked yet (a comment the app just posted), and such a
	// comment waits for the next read before the manager handles it.
	Tier Tier `json:",omitempty"`
	// ByFactory marks the factory's own publication comment.
	ByFactory bool `json:",omitempty"`
}

// FileChange is one file a pull request changes, with its line counts.
type FileChange struct {
	Path    string
	Added   int
	Removed int
}

// CheckRun is one check on a pull request's head: its name, its state (the
// run's conclusion when it finished, otherwise its status: `success`,
// `failure`, `in_progress`, `queued`), and its page.
type CheckRun struct {
	Source string `json:",omitempty"`
	AppID  int    `json:",omitempty"`
	Name   string
	State  string
	URL    string
	// StartedAt and CompletedAt are when the forge says the check began and
	// finished, as read; zero is not known (a commit status carries neither,
	// and a check that has not finished has no CompletedAt). A reader shows a
	// duration only when both are set, never one guessed from the clock.
	StartedAt   time.Time `json:",omitzero"`
	CompletedAt time.Time `json:",omitzero"`
}

// Event is one line of an item's activity: when, and what, in a few plain
// words (`arrived from github`, `read`, `talked`).
type Event struct {
	At   time.Time
	What string
}

// Ref is the item's short display name: #123, job 21, or ci.
func (it Item) Ref() string {
	if it.Kind != KindCI && it.Num == 0 {
		return "job " + itoa(it.ID)
	}
	return it.KeyRef()
}

// KeyRef preserves the short reference used by saved chat markers and selectors.
func (it Item) KeyRef() string {
	if it.Kind == KindCI {
		return "ci"
	}
	if it.Num == 0 && it.ID > 0 {
		return "#" + itoa(it.ID)
	}
	return "#" + itoa(it.Num)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// Shift is the handover: what happened since the person last looked.
// SpentToday is the spend placed today ([placedToday]), separate from Spent.
type Shift struct {
	Since       time.Time
	Shipped     int
	Arrived     int
	Asked       int
	Handled     int
	Spent       float64
	SpentToday  float64
	MergedToday int
	MergedWeek  int
	Hours       [24]int
	Shipping    []string
}

// Snapshot is everything a frame needs, copied off the loop. A frame reads
// memory only (framedisk law), so the seam hands over values, never a store.
type Snapshot struct {
	// People holds queue identity summaries; repository reads supply the live map.
	People  map[string]PersonSummary
	Now     time.Time
	Repos   []Repo
	Items   []Item
	Benches int
	Daily   float64
	Rail    float64
	Shift   Shift
	Sources []SourceInfo // what is connected; the chat is always one

	// Busy is what is in flight on single items right now, by item id:
	// `reading` while the triage worker is on it, `refreshing` while a
	// [Seam.Refresh] of it runs. An item not in it is idle. Nil is nothing in
	// flight.
	Busy map[int]string
	// BusyAll is the whole floor's refresh while it runs, in the words the
	// floor draws (`refreshing 8 items · 3 done`), and "" otherwise.
	BusyAll string
	// LastReadCost is what the last triage read cost in dollars, the figure
	// the floor's `~$0.0004` note quotes; 0 is not known, and draws nothing.
	LastReadCost float64
	// ScoutPrice is what one Look closer typically costs (the median of the
	// floor's scouts), the figure its button quotes; 0 is none ran yet.
	ScoutPrice float64
	// Marked is the floor's own marks, by item id: the new items the foreman
	// (or anything else behind [Seam.Mark]) proposed for the next launch,
	// kept by the store so every window reads the same ones. Each is also
	// drawn as its item's Marked. Nil is nothing marked.
	Marked []int
	// Checkouts is where this machine has each of the floor's repositories
	// checked out, by the name the floor shows, for the repositories it knows
	// a folder for; a repository not in it has no checkout here, and the
	// first step of a run of its items clones one ([Seam.CheckoutOf] says
	// whether it can). NIL IS A SEAM THAT DOES NOT SAY,
	// which the surface reads as nothing to check; a seam that knows where
	// repositories are checked out answers a map, empty when it knows none.
	Checkouts map[string]string
}

// RepoNamed finds a repo in the snapshot.
func (s Snapshot) RepoNamed(name string) (Repo, bool) {
	for _, r := range s.Repos {
		if r.Name == name {
			return r, true
		}
	}
	return Repo{}, false
}

// Count is how many items stand in a state.
func (s Snapshot) Count(st State) int {
	n := 0
	for _, it := range s.Items {
		if it.State == st {
			n++
		}
	}
	return n
}

// Asked is one question a step of an item's run asked: every such question
// goes to the item's manager first, which answers it from the issue, the
// recipe and the stages, or sends it on to the person.
type Asked struct {
	// Stage is the step that asked, by its one word.
	Stage string
	// Question is the question in one line, and Options its answers when it
	// offered some, with Pick the one the step would take.
	Question string
	Options  []string
	Pick     string
	// At is when the step asked.
	At time.Time
	// With is who holds the question now: [AskedManager] or [AskedYou].
	With string
	// Why is the manager's reason for sending it to the person, "" for none.
	Why string
	// Person says the step marked the question as one only a person can
	// answer (the ask tool's judgement kind): it goes straight to the person,
	// and the manager is never given a turn on it ([PersonFirst]).
	Person bool `json:",omitempty"`
}

// The reasons a step's question goes straight to the person, said where the
// manager's own reason would be ([Asked.Why]). WhyManualAsksYou is no longer
// given: it stays for the questions a job saved in Manual still carries.
const (
	WhyManualAsksYou = "Manual: every step question comes to you"
	WhyOnlyAPerson   = "the step said only a person can answer this"
)

// PersonFirst is why a step's question skips the job's manager and goes
// straight to the person, "" when the manager answers first as usual. Only a
// question the step marked as needing a person does, in every mode. A STEP'S
// QUESTION GOES TO THE MANAGER FIRST IN MANUAL TOO (the owner's decision of
// 2026-11-17): Manual keeps the plan and everything public for the person,
// and a question about the work is neither. It reads no pipeline's or step's
// name.
func PersonFirst(_ Item, q Asked) string {
	if q.Person {
		return WhyOnlyAPerson
	}
	return ""
}

// AnsweredBy names who answered a recorded step question ([Question.With]):
// the job's manager in the person's place, or the person.
const AnsweredByManager = "manager"

// KeepManagerAnswer records on the job a step's question the manager answered
// in the person's place, beside the person's own answers
// ([Item.AnsweredQuestions]), so the job's page can show "Manager answered for
// you" with a way to override it, and its Brief can say so.
//
// AN ANSWER GIVEN FOR THE PERSON IS NEVER INVISIBLE. The manager answering a
// step's question first is the design; doing it with nothing on the job a
// person can read was not, and a live run had the manager settle a preference
// only the person held, twice, with no trace.
func (it *Item) KeepManagerAnswer(q Asked, answer string, now time.Time) {
	at := q.At
	if at.IsZero() {
		at = now
	}
	it.AnsweredQuestions = append(it.AnsweredQuestions, Question{
		Text: q.Question, FromStep: q.Stage, Kind: "asked", With: AskedManager, State: "answered",
		Options: append([]string(nil), q.Options...), Pick: q.Pick, At: &at,
		Answer: &Answer{By: AnsweredByManager, Text: answer, At: now},
	})
	if over := len(it.AnsweredQuestions) - AnswersMost; over > 0 {
		it.AnsweredQuestions = it.AnsweredQuestions[over:]
	}
}

// Who holds a step's question ([Asked.With]).
const (
	AskedManager = "manager"
	AskedYou     = "you"
)

// WorkState names execution that is waiting for its files or carrying an
// approval out. A queued job stays on its machine even while it is offline.
func (it Item) WorkState() string {
	if it.State == StateQueued && it.WorktreeMachine != "" {
		word := "waiting for " + it.WorktreeMachine
		if it.Publishing {
			return "publishing · " + word
		}
		return word
	}
	if it.Publishing {
		return "publishing"
	}
	return ""
}

// ManagerAnswer is an idempotency receipt for one exact manager decision. Phase,
// round and chat keep a delayed redelivery from reaching another step attempt.
type ManagerAnswer struct {
	QuestionID string
	Manager    string
	Words      string
	Stage      string
	Phase      int
	Round      int
	Chat       string
	At         time.Time
}

// TeamRequested is where a routing rule sent an item as a team request: the
// team, its intake workstream and the task made there.
type TeamRequested struct {
	Team string    `json:"team"`
	WS   string    `json:"ws"`
	Task string    `json:"task"`
	At   time.Time `json:"at"`
}
