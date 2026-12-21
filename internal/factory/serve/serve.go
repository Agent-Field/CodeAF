// Package serve exposes the factory seam over HTTP so every client reads the
// same floor without knowing where its store lives.
package serve

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/route"
	"github.com/Agent-Field/codeaf/internal/phoneaside"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phonepush"

	"github.com/Agent-Field/codeaf/internal/buildinfo"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/run"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
	"github.com/Agent-Field/codeaf/internal/githubcalls"
	"github.com/Agent-Field/codeaf/internal/redact"
)

// JobFolders is a drop's reach into this machine: the job's local branch and
// its worktree folder, as the runner made them (internal/factory/run's
// Workdirs). Nothing it does reaches GitHub.
type JobFolders interface {
	// Work is what deleting the job's local branch and folder would lose. An
	// error is work that could not be read, which a drop treats as work.
	Work(factory.Item) (run.Work, error)
	// Discard deletes them once nothing on this machine still runs the job.
	Discard(factory.Item) error
}

// Config is supplied by the host so the handler never reads a person's home
// or guesses the published address from a client-controlled Host header.
type Config struct {
	// OrganizationRunnersOnly disallows team members' own workers.
	OrganizationRunnersOnly bool
	// OrgRecallModel resolves the configured organization model and text rates.
	OrgRecallModel OrgRecallModel
	// OrgModels lists the text models offered by the organization's provider.
	OrgModels  func(ctx context.Context, key string) ([]api.OrgModel, error)
	Push       phonepush.Sender
	PhoneAside phoneaside.Model
	// PassJudge answers the condition of a `manager when …` approve step for
	// Auto ([factory.PassOf]): the factory's AI filter, on its default model.
	// Nil leaves every such approval to a person, with the reason said.
	PassJudge route.Judge
	// Stalled gives the manager of a stalled job one turn on it (watchdog.go):
	// the host puts the stall's facts to the job's own conversation, which may
	// move the job through its own doors, and answers what the manager said.
	// It is called off the settle pass, one turn at a time for a job, under a
	// context that ends when the service closes. Nil is a factory with no
	// manager to ask: a stall then goes straight to the job's person.
	Stalled func(ctx context.Context, it factory.Item, stall factory.Stall) (said string, err error)
	// Stopped gives the main agent of a job its one turn on a stop it may
	// decide (handoff.go): the host puts the stop to the job's own
	// conversation, which carries its decision out through the manager_decide
	// door, and answers what the main agent said. wait is what the person
	// would be asked for. It is called off the settle pass, one turn at a
	// time for a job, under a context that ends at the handoff's deadline or
	// when the service closes. Nil is a factory with no main agent: every
	// stop then goes straight to the job's person. A host with nobody to ask
	// just now answers [ErrNotAsked].
	Stopped func(ctx context.Context, it factory.Item, wait factory.Wait) (said string, err error)
	// Scout is Look closer on this factory (scout.Door.Look): nil when the
	// factory has no model to look with, and the route then says so.
	Scout func(ctx context.Context, id int, refresh bool) (factory.Scout, bool, error)
	// Read is a person's Read of chosen jobs (triage.ReadThese), whether or
	// not new issues are read as they arrive: nil when the factory has no
	// read, and the route then says so.
	Read func(ctx context.Context, ids []int) api.ReadResult

	// GitHubToken supplies the local profile credential only on a solo host.
	GitHubToken func(context.Context) string

	// Mode is solo or team; an unset mode follows the host access configuration.
	Mode string
	// LoopbackTrust is optional because solo hosts and team hosts have different defaults.
	LoopbackTrust *bool
	// DefaultModel answers the model a job's steps run on when it names none,
	// for the queue's `model`. Nil when this factory does not know it: a
	// runner elsewhere decides with its own settings.
	DefaultModel func() string
	// RunnerModels answers what this factory's own runner knows about models
	// (its effort models, its person's worker model, its launch model, whether
	// it runs every task on one), for each read job's and step's runs_on
	// ([factory.StepModel]). Nil when this factory's runners are elsewhere.
	RunnerModels func() factory.RunnerModels
	// ProfileDir resolves the solo factory's existing GitHub connection for setup reads.
	ProfileDir string
	// OperatorLogin names a solo host; team identity comes from the persisted claim.
	OperatorLogin string
	// ChangeAssignee mirrors a person's decision to GitHub before storing it.
	ChangeAssignee func(context.Context, factory.Item, string) error
	// Folders is the job work on this factory's own machine, which a drop
	// reads before it deletes it. Nil is a factory that keeps no job folders
	// of its own, whose drop deletes nothing.
	Folders JobFolders
	// DeleteChats deletes a job's conversations on this factory's own
	// machine: the crew the factory made for it and every conversation the
	// factory recorded for it, its agent's and each step's of every round.
	// Drop calls it, and Bring back again for whatever is still named, with
	// the job as it stood, once the job no longer names them; a job naming
	// none deletes nothing. Nil is a factory that keeps no conversations of
	// its own, whose drop deletes none.
	DeleteChats func(factory.Item) error

	// PersonProfile reads cached public GitHub identity, including outside authors.
	// It may wait on GitHub, so only the card about one person uses it.
	PersonProfile func(context.Context, string) (factory.GitHubPerson, error)
	// PersonKnown answers the identity already read for a handle without
	// waiting on GitHub, and asks for it to be read when it is not. Every list
	// of people (the queue's above all) reads it, so a queue naming hundreds
	// of authors never waits on hundreds of profile reads; the next read
	// carries what arrived. Nil falls back to PersonProfile.
	PersonKnown func(string) (factory.GitHubPerson, bool)
	// CodeOwners reads a watched repository's cached default-branch ownership.
	CodeOwners func(context.Context, string) ([]factory.CodeOwner, error)
	// Route runs the factory's routing over its new jobs now (the intake
	// pass), so a job a person just gave a repository is routed without
	// waiting for the next poll. Nil leaves it to that poll, which is nudged.
	Route func(context.Context) error
	// WorkstreamAgent answers a message to an organization workstream's agent
	// on this server (workstream_agent.go), with the organization's own model
	// key. Nil is a server that runs no agents: it never offers "server" as
	// where they run.
	WorkstreamAgent AgentRunner
	// AfiExternalUndoers compensates creations on the viewer's original
	// provider connection. An absent adapter leaves its receipts visible.
	AfiExternalUndoers map[string]AfiExternalUndoer
	// WorkstreamAgentModel answers the model, with any effort suffix, that
	// [Config.WorkstreamAgent] runs an ordinary message on for the
	// conversation whose profile folder is profile. Nil says nothing.
	WorkstreamAgentModel func(profile string) string
	// TaskCommentEstimate checks the selected model's allow rules and quotes
	// a named-agent comment without running a model.
	TaskCommentEstimate func(ctx context.Context, key, model, text string) (float64, error)
	AfiPlanningEstimate func(ctx context.Context, key, model, text string) (float64, error)
	AfiBriefModel       func() string
	AfiBriefPrice       func(context.Context, string, string) (factory.AfiPrice, error)
	AfiAskContextRun    func(context.Context, string, string, string, factory.AfiPrice) (string, string, float64, error)
	AfiBriefRun         func(context.Context, string, string, string, factory.AfiPrice) (string, float64, error)
	// AfiBriefPreviewRun writes a sample brief in a style under an approved
	// preview quote; nil serves no brief preview.
	AfiBriefPreviewRun func(context.Context, string, string, string, factory.AfiPrice, factory.AfiBriefStyle) (string, float64, error)
	// OrgLearnRun reads one chunk of the organization's admitted inputs with
	// the Afi model route and answers the learned pages as JSON, with the
	// provider's dollar receipt. It shares AfiBriefModel and AfiBriefPrice.
	OrgLearnRun func(context.Context, string, string, string, factory.AfiPrice) (string, float64, error)
	// OrganizeSuggestRun asks the organization's model, within the approved
	// price, where a person's unfiled chats and files belong
	// (org_organize_suggest.go): key, model, input, price -> a JSON list of
	// {id, to, why}, what it cost. Nil offers no proposed moves.
	OrganizeSuggestRun    func(context.Context, string, string, string, factory.AfiPrice) (string, float64, error)
	FollowSummaryEstimate func(ctx context.Context, key, model, text string) (float64, error)
	// TextModel is the model a text call that names model runs on: the
	// host's one-model pin, whatever the call names. EVERY QUOTE IS BOUND TO
	// IT, so a quote, its send and its receipt name one model. Nil is model.
	TextModel     func(model string) string
	FollowSummary func(ctx context.Context, key, model, text string, ceiling float64) (prose, servedModel string, usd float64, err error)
	AfiSources    AfiSourceConfig
	// WorkstreamAgents lists the named agents and crews a workstream's tasks
	// may be done by (workstream_task_doers.go). It is THE SEAM for the
	// organization's agent list (org-space DESIGN §4.6): nil is an
	// organization with no shared agents yet, where only Afi, its people and
	// its chats do tasks.
	WorkstreamAgents func(factory.OrgWorkstream) []WorkstreamAgent
	// Pipeline reads the same repository rules as intake, including personal limits.
	Pipeline func(context.Context, string, string) (pipeline.File, error)
	// JobPipeline reads the pipeline one job is bounded by, with the same
	// limits and the factory's rules (pipeline.JobFile): the factory's copy
	// the job carries ([factory.Item.PipelineCopy]), else main's file alone
	// for a job decided on it, else, for a job not decided yet, what Pipeline
	// reads of its repository. dir is its checkout, "" when not known. Nil
	// reads the carried copy alone, else Pipeline, which a host that keeps
	// copies must not rely on: it sets JobPipeline.
	JobPipeline func(ctx context.Context, it factory.Item, dir string) (pipeline.File, error)
	// Recheck reads how one GitHub item stands right now, in one request
	// ([factorygithub.Standing]): "" while it is open, "closed" or "merged"
	// when it ended. A person's start asks it first, so an issue closed on
	// GitHub is finished instead of run. Nil starts on what the floor knows.
	Recheck func(context.Context, factory.Item) (factory.SourceStanding, error)
	Address string
	// HSTSSubdomains adds includeSubDomains to HSTS, for an operator who
	// owns the whole name and serves every name under it over HTTPS. Off by
	// default: the passkey cookie is __Host- already, so nothing here needs
	// it, and it would break a plain-HTTP site below the name.
	HSTSSubdomains bool
	Version        string
	AccessToken    string
	// GitHubClientID enables GitHub device sign-in; Team optionally restricts handles.
	GitHubClientID string
	Team           []string
	// RelayURL is the address of the relay this organization runs for its members' computers (`relay_url` in the host config),
	// empty when it runs none. GET /v1/org tells it to anyone signed in; it is never used by the server itself.
	RelayURL string
	// GitHubHTTPClient permits a fake transport while keeping production URLs fixed.
	GitHubHTTPClient *http.Client
	// ActsClient, when set, is the GitHub client public acts are carried out
	// with for a sign-in (acts.go), and the pull request marked ready with
	// (pr_ready.go), in place of the real one: a whole-factory test supplies
	// its own forge. Nil is GitHub itself.
	ActsClient func(token string) factorygithub.API
	// Now supplies the session clock, including pruning at startup.
	Now func() time.Time
	// TokensPath names access-token rows beside the host config. Empty means
	// only AccessToken is accepted. It is read on each request so a revoke
	// applies without restarting the service.
	TokensPath string
	// SendMail sends one plain-text email. Nil is a server with no mailer:
	// an invite is then a link to copy, and nothing says it was emailed.
	SendMail     func(ctx context.Context, to, subject, body string) error
	PollingEvery time.Duration
	// GitHubLimit is when GitHub's spent rate limit resets, zero when it is
	// not spent. About says it, so an app can show why nothing is read.
	GitHubLimit func() time.Time
	// Store enables worker writes to the same documents the local runner uses.
	Store *store.Store
	// LeaseOptions supplies the claims desk's TTL and deterministic clock.
	LeaseOptions lease.Options
	// PullWait bounds long polling; zero uses 30 seconds and larger values are capped.
	PullWait time.Duration
	// Record is supplied by the host at the same root as the job store.
	Record *record.Record
	// RecordApproval supports hosts that bind recording through their own door.
	RecordApproval func(ctx context.Context, id int, edited bool) (event string, err error)
	// Root is the factory directory the event stream watches. Empty means
	// the stream stays open and sends no ticks, which is a handler with no
	// store of its own rather than a broken watch.
	Root string
	// Name is the factory's display name. Empty uses the first watched
	// repository's owner, or this machine's short hostname without repositories.
	Name string
	// ServedBy is tui, app or factory. App requires the per-launch host token
	// on every person route, including about, and never trusts loopback.
	ServedBy string
	// Access is loopback, token or tailnet. Empty is derived.
	Access string
	// Needs is what a joiner must present: none, token or device.
	// Empty is derived from Access. device is only what the host sets.
	Needs string
	// TrustedProxies are the addresses whose X-Forwarded-For and
	// X-Forwarded-Proto are believed. Empty believes nobody's, and a request
	// that carries them anyway is never treated as a caller on this machine.
	TrustedProxies []netip.Prefix
	// SpentToday is the runner's day figure when this process holds the
	// ledger. Nil uses the floor's own reading of the same rule.
	SpentToday func() float64
	// Canvas runs canvas-core for the organization's canvases (`canvas
	// rpc`). Nil keeps no canvases: the /v1/canvases routes are left off.
	Canvas *canvasrpc.Sidecar
	// ServerKey is the raw text of CODEAF_SERVER_KEY: 64 hexadecimal
	// characters, or the base64 of 32 bytes. It seals the keys people store on
	// a team organization server (credentials.go), whether or not hosted chats
	// are on. Empty leaves the sealed store locked so no personal keys can be
	// saved.
	ServerKey string
	// AppHosted marks an organization server running in-process inside the
	// desktop app. It keeps no personal keys.
	AppHosted bool
	// Hosted turns on chats that run on the organization's own machine, with
	// the /v1/hosted routes and the /v1/model address a hosted chat reaches
	// its model through (hosted_proxy.go). Nil, the default, registers
	// nothing and changes no path's answer.
	Hosted *HostedConfig
	// FactoryMeter turns on the Factory's model door, its grants and its
	// spend reads (factory_meter.go). Nil, the default, registers nothing.
	FactoryMeter *FactoryMeterConfig
	// ServerModelKey is the server's own provider key from its environment
	// (CODEAF_FACTORY_MODEL_KEY, else OPENROUTER_API_KEY): what the server's own
	// AI features call models with when Settings holds no key. It is never
	// answered by any route, not even its tail.
	ServerModelKey string
}

// Handler keeps the seam and host identity together for every response.
type Handler struct {
	passiveReads  map[passiveRoute]passiveCredential
	passiveGitHub map[passiveRoute]bool
	handoffMu     sync.Mutex
	handoffQuotes map[string]handoffStartQuote

	asideQuotes   phoneaside.Quotes
	phoneFeed     phonefeed.Feed
	phonePush     *phonepush.Store
	stopPhonePush func()
	// drivers holds each organization workstream's driver hand
	// (workstream_driver.go).
	drivers driverHands
	// agentDesk holds each organization workstream's server agent and its
	// conversation (workstream_agent.go).
	agentDesk agentDesk
	// runOnStates is what runner chats' computers last said (chat_run_on_state.go).
	runOnStates             runOnStates
	taskChatStarts          sync.Mutex
	commentQuotes           commentQuotes
	taskRetryQuotes         taskRetryQuotes
	afiMu                   sync.Mutex
	afiClosed               bool
	stopAfi                 func()
	organizePlans           orgOrganizePlans
	orgRecall               orgRecallState
	orgModelsCache          orgModelsCache
	afiOAuth                afiOAuthState
	afiRefresh              chan struct{}
	projectTemplatePreviews projectTemplatePreviews
	afiAskQuotes            afiAskQuotes
	grantSweeper            grantSweeper
	// ordersTimer wakes for the soonest standing order due in any
	// organization workstream (workstream_orders.go).
	ordersMu     sync.Mutex
	ordersTimer  *time.Timer
	ordersClosed bool
	// chaseTimer wakes every [inviteChaseEvery] to ask the owners of tasks
	// that wait on someone invited who has not joined (invite_chase.go). It
	// shares ordersMu and ordersClosed with the orders' timer.
	chaseTimer *time.Timer
	// ciTimer wakes every [ciWatchEvery] to read the CI that standing orders
	// watch (workstream_order_ci.go). It shares ordersMu and ordersClosed.
	ciTimer *time.Timer
	// workerSettled is when a runner's request last settled the floor
	// ([Handler.workerSettleDue]).
	workerSettleMu sync.Mutex
	workerSettled  time.Time
	setupMu        sync.Mutex
	setupBusy      bool
	setupClosed    bool
	// setupContinuing is held by a Continue from the moment it decides to stop
	// the reader until it saves its own step, so nothing starts reading again
	// in between.
	setupContinuing bool
	setupCancel     context.CancelFunc
	setupDone       chan struct{}
	setupTimer      *time.Timer
	accessMu        sync.Mutex
	botCreateMu     sync.Mutex
	accessFlows     map[string]accessLinkFlow
	// commentFlights holds the jobs with a comment on their issue being
	// posted by this handler (issue_comment.go).
	commentFlights sync.Map
	// pastLimitTold is each project and month already told it went past its
	// monthly limit (scope_limits.go tellPastLimit).
	pastLimitTold sync.Map
	// canvasUnreadTurns is one lock for each canvas whose unread comments the
	// agent door has handed over (workstream_agent_canvas.go canvasUnreadTurn).
	canvasUnreadTurns sync.Map
	// uploadWords holds each upload's words for a Files search, by the
	// sha256 its bytes are kept under (workstream_files_search.go).
	uploadWords uploadWordCache

	// reposMu serializes every change to the watched list: the single-repo switch
	// reads, edits and saves it, so any other writer must queue behind it. It is
	// never held over the event append or any network call.
	reposMu   sync.Mutex
	reposRead reposReader

	jobsMu     sync.Mutex
	jobsTimer  *time.Timer
	tierTimer  *time.Timer
	jobsClosed bool
	jobsBusy   sync.WaitGroup
	// judging holds the manager-when approvals being judged now, by job and
	// key, so one approval is never judged twice at once.
	judgingMu sync.Mutex
	judging   map[int]string
	// repairing is held while one settle sends Auto repairs back, so two
	// settles at once never count two attempts for one send-back.
	repairing sync.Mutex
	// floorList, when set, is how a test counts floor reads. A real handler
	// leaves it nil and reads the store.
	floorList func(*store.Store) ([]factory.Item, error)
	// floorKept is the last look that found nothing due. A later request
	// skips the decode while those files and the clock still say so.
	floorKept floorLook
	// stalls is the stall watchdog's manager turns in flight (watchdog.go).
	stalls stallWatch
	// acts is the one sender of public acts (acts.go).
	acts actRun

	// teamOwnership answers whether a team owns a workstream (teams.go);
	// nil means no team owns any.
	teamOwnershipMu sync.Mutex
	teamOwnership   TeamOwnership

	seam    factory.Seam
	areas   repoAreas
	config  Config
	factory api.Factory
	// orgName is the name "Start your organization" gave it, read by
	// factoryNow (org_setup.go); nil is the name it was started with.
	orgName atomic.Pointer[string]
	// setupFault, in tests alone, refuses one part of a set-up press by its
	// key (org_setup.go), so a press that fails half way can be watched.
	setupFault func(key string) error
	mux        *http.ServeMux
	watch      *rootWatch

	workers   *workerService
	sessions  *accessSessions
	auth      *deviceFlows
	viewer    *viewerState
	consentMu sync.Mutex
	joinMu    sync.Mutex
	// pwGuard throttles password tries by username and by address
	// (password_policy.go), made on first use.
	pwOnce  sync.Once
	pwGuard *passwordGuard
	// accounts is accounts.json as last read (password_accounts.go).
	accounts accountsCache
	links    tokens.Cache
	// passkeys holds the WebAuthn ceremonies in flight (passkey.go).
	passkeys       passkeyState
	replays        replayCache
	machinesMu     sync.Mutex
	machines       map[string]machineRow
	machinesTimer  *time.Timer
	machinesClosed bool

	// Who has an organization item open (org_presence.go), and the item
	// kinds presence knows with who may view each.
	presenceDesk  presenceDesk
	presenceKinds map[string]presenceKind
	// canvasFrames caches each canvas's live node ids for its frame documents.
	canvasFrames canvasFrames
	// docs is the organization's live documents (docs.go).
	docs docService
	// personKeys is the sealed store of people's own keys on a team
	// organization server, nil when this server keeps none. personKeysErr says
	// why it cannot be used (no server key, a wrong one, a file it cannot
	// read): a person's key that EXISTS but cannot be opened is refused, never
	// replaced by the organization's.
	personKeys    *personKeys
	personKeysErr error
}

// New binds the seam's reads and verbs; absent doors refuse rather than panic.
func New(seam factory.Seam, config Config) *Handler {
	if config.ServedBy == "app" {
		config.Access = "token"
	}
	if config.Version == "" {
		config.Version = buildinfo.String()
	}
	h := &Handler{config: config, afiRefresh: make(chan struct{}, 1),
		factory: api.Factory{Address: config.Address, Version: config.Version}, mux: http.NewServeMux()}
	h.seam = h.areas.remembering(seam)
	h.factory.Name = factory.DisplayName(config.Name, h.nameRepos())
	h.loadOrgName()
	h.sessions = &accessSessions{ids: make(map[string]accessSession), now: time.Now}
	if config.Now != nil {
		h.sessions.now = config.Now
	}
	h.auth = &deviceFlows{pending: make(map[string]*deviceFlow)}
	// A named doer is checked against the agents the store keeps for each
	// workstream, unless the door supplied its own list (org_agent_doers.go).
	if h.config.WorkstreamAgents == nil {
		h.config.WorkstreamAgents = h.sharedWorkstreamAgents
	}
	h.viewer = newViewerState()
	h.sessions.err = h.loadSessions()
	if _, err := tokens.LoadOperator(config.TokensPath); err != nil {
		h.sessions.err = err
	}
	h.route("/v1/auth/device", map[string]http.HandlerFunc{http.MethodPost: h.startDevice, http.MethodDelete: h.cancelDevice})
	h.route("/v1/auth/device/poll", map[string]http.HandlerFunc{http.MethodPost: h.pollDevice})
	h.route("/v1/auth/password", map[string]http.HandlerFunc{http.MethodPost: h.passwordSignIn})
	h.route("/v1/me/password", map[string]http.HandlerFunc{http.MethodPost: h.passwordChange})
	h.passkeyRoutes()
	h.route("/access", map[string]http.HandlerFunc{http.MethodGet: h.accessPage, http.MethodPost: h.accessPage})
	h.route("/v1/access/revoke-sessions", map[string]http.HandlerFunc{http.MethodPost: h.revokeSessions})
	h.read("/v1/queue", h.queue)
	h.read("/v1/jobs/{id}", h.job)
	h.read("/v1/jobs/{id}/files/{file}", h.claimFile)
	h.read("/v1/jobs/{id}/thread", h.thread)
	h.read("/v1/jobs/{id}/steps/{step}/conversation", h.stepConversation)
	h.read("/v1/events", h.events)
	h.initPhonePush()
	h.phoneHistoryRoutes()
	h.phoneCatalogRoutes()
	h.phoneAsideRoutes()
	h.read("/v1/phone/needs", h.phoneSpace)
	h.read("/v1/phone/changes", h.phoneSpace)
	h.read("/v1/phone/receipt", h.phoneOrgReceipt)
	h.read("/v1/phone/receipts", h.phoneOrgReceipts)
	h.route("/v1/phone/decide", map[string]http.HandlerFunc{http.MethodPost: h.phoneOrgDecision})
	h.read("/v1/job-events", h.jobEvents)
	h.markPassiveRead(http.MethodGet, "/v1/setup/readiness")
	h.read("/v1/setup/readiness", h.setupReadiness)
	h.route("/v1/repos", map[string]http.HandlerFunc{http.MethodGet: h.repos, http.MethodPut: h.setRepos})
	h.read("/v1/repos/{owner}/{repo}/pipeline", h.pipeline)
	h.read("/v1/repos/{owner}/{repo}/pipeline/edit-source", h.pipelineEditSource)
	h.read("/v1/repos/{owner}/{repo}/pipeline/last-change", h.pipelineLastChange)
	h.read("/v1/repos/{owner}/{repo}/read", h.repoRead)
	h.markPassiveReadAskingGitHub(http.MethodGet, repoIssuesPath)
	h.read(repoIssuesPath, h.repoIssues)
	h.read("/v1/repos/{owner}/{repo}/pipeline/prs", h.pipelinePRs)
	h.read("/v1/repos/{owner}/{repo}/dryrun", h.dryrun)
	h.read("/v1/repos/{owner}/{repo}/estimate", h.estimateNew)
	h.read("/v1/repos/{owner}/{repo}/step-estimates", h.stepModelEstimates)
	h.read("/v1/repos/{owner}/{repo}/facts", h.repoFacts)
	h.route("/v1/repos/{owner}/{repo}/branch-prefix", map[string]http.HandlerFunc{http.MethodPut: h.setRepoBranchPrefix})
	h.read("/v1/github", h.github)
	h.route("/v1/github/reader", map[string]http.HandlerFunc{http.MethodPut: h.setGitHubReader})
	h.route("/v1/github/grant", map[string]http.HandlerFunc{http.MethodPut: h.grantGitHub})
	h.route("/v1/github/poll", map[string]http.HandlerFunc{http.MethodPost: h.pollGitHub})
	h.read("/v1/about", h.about)
	h.read("/v1/me", h.me)
	h.route("/v1/me/takes_unassigned", map[string]http.HandlerFunc{http.MethodPut: h.setTakes})
	h.read("/v1/members", h.members)
	h.read("/v1/people/{handle}", h.person)
	h.route("/v1/messages/direct/{peer}", map[string]http.HandlerFunc{http.MethodGet: h.orgDirectThread, http.MethodPost: h.orgDirectSend})
	h.read("/v1/messages/mentions", h.orgMentionInbox)
	h.route("/v1/links/unfurl", map[string]http.HandlerFunc{http.MethodPost: h.orgLinkUnfurl})
	h.route("/v1/messages/direct/{peer}/{message}/unfurl", map[string]http.HandlerFunc{http.MethodDelete: h.orgDismissUnfurl})
	h.read("/v1/me/sessions", h.mySessions)
	h.route("/v1/me/sessions/signout-others", map[string]http.HandlerFunc{http.MethodPost: h.signOutOthers})
	h.route("/v1/me/sessions/{id}", map[string]http.HandlerFunc{http.MethodDelete: h.deleteSession})
	h.read("/v1/audit", h.audit)
	h.read("/v1/publish/codes", h.publishCodes)
	h.verbs()
	h.taskRoutes()
	h.scoutRoutes()
	h.readRoutes()
	h.workerRoutes()
	h.v2Routes()
	h.route("/v1/factory-setup/{id}", map[string]http.HandlerFunc{http.MethodGet: h.factorySetup, http.MethodPost: h.factorySetup})
	h.route("/v1/factory-setup", map[string]http.HandlerFunc{http.MethodPost: h.factorySetup})
	h.route("/v1/factory-access", map[string]http.HandlerFunc{http.MethodGet: h.factoryAccess, http.MethodPost: h.factoryAccess})
	h.read("/v1/factory-days/today", h.factoryDay)
	h.read("/v1/spend/repos", h.spendRepos)
	h.read("/v1/spend/models", h.spendModels)
	h.read("/v1/pipelines/performance", h.pipelinePerformance)
	h.jobVerbs()
	h.goAheadRoutes()
	h.teamRoutes()
	h.inviteRoutes()
	h.workstreamRoutes()
	h.presenceRoutes()
	h.docRoutes()
	h.orgKeyRoutes()
	h.orgScopeRoutes()
	h.orgModelsRoutes()
	h.agentRoutes()
	// Settles the task runs a restart cut off, and those that went quiet.
	h.startTaskSweep()
	h.orgSetupRoutes()
	h.chatRoutes()
	h.accessRoutes()
	h.hostedRoutes()
	h.personalKeyRoutes()
	h.factoryMeterRoutes()
	h.botRoutes()
	h.sweepChatDeletions()
	h.reconcileChatFolders()
	h.backfillChats()
	h.adoptHostedPlacements()
	h.backfillSessions()
	h.startGrantSweep()
	h.mySpaceRoutes()
	h.afiRoutes()
	h.orgAgentRoutes()
	h.orgAgentAskRoutes()
	h.orgLibraryRoutes()
	h.orgLearningRoutes()
	h.accessAskRoutes()
	h.searchRefRoutes()
	h.orgLibraryRoleRoutes()
	h.orgSkillRoutes()
	h.orgOrganizeRoutes()
	// After presence and the documents, so a canvas registers its own
	// presence kind and the canvas half of the documents' access.
	h.canvasRoutes()
	h.workstreamCanvasCommandRoutes()
	if config.Store != nil {
		// A team that owns an organization workstream cannot be deleted.
		h.SetTeamOwnership(config.Store)
	}
	h.jobScreens()
	h.scheduleJobTimer()
	h.scheduleOrderTimer()
	h.startConfiguredAfi()
	h.scheduleInviteChase()
	h.scheduleCIWatch()
	if config.Store != nil {
		h.setupMu.Lock()
		if saved, err := h.loadSetup("local"); err == nil {
			h.startSetup(saved)
		}
		h.setupMu.Unlock()
	}
	h.mux.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		h.fail(w, http.StatusNotFound, api.EndpointNotFound)
	})
	// The dashboard lives in the codeaf app; outside /v1 the factory only says so.
	h.read("/", h.root)
	if root := strings.TrimSpace(h.eventRoot()); root != "" {
		h.watch = watchRoot(root)
	}
	h.machineEvents()
	h.startPhonePush()
	return h
}

// root answers any path outside /v1 with one plain line, never a page.
func (h *Handler) root(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "codeaf factory %s \u2014 open it in codeaf (TUI) or the codeaf app; API at /v1\n", h.factory.Version)
}

// Close stops the filesystem watch. The HTTP server can still be running;
// a change after Close is not delivered.
func (h *Handler) Close() {
	if h != nil {
		if h.stopPhonePush != nil {
			h.stopPhonePush()
		}
		h.closeHostedGuests()
		h.closeHostedModels()
		h.closeFactoryModels()
		h.closeHostedRemovals()
		h.closeGrantSweep()
		h.closeOrders()
		h.closeAfi()
		h.closeAgents()
		h.closeDocs()
		h.reposRead.mu.Lock()
		h.reposRead.closed = true
		if h.reposRead.cancel != nil {
			h.reposRead.cancel()
		}
		walk := h.reposRead.walk
		h.reposRead.mu.Unlock()
		if walk != nil {
			<-walk.done
		}
		h.setupMu.Lock()
		h.setupClosed = true
		if h.setupTimer != nil {
			h.setupTimer.Stop()
		}
		if h.setupCancel != nil {
			h.setupCancel()
		}
		var setupDone chan struct{}
		if h.setupBusy {
			setupDone = h.setupDone
		}
		h.setupMu.Unlock()
		// A cancelled setup worker still finishes its last write; nothing may
		// write into the factory's folder once Close has returned.
		if setupDone != nil {
			<-setupDone
		}
	}
	if h != nil {
		h.jobsMu.Lock()
		h.jobsClosed = true
		if h.tierTimer != nil {
			h.tierTimer.Stop()
		}
		if h.jobsTimer != nil {
			h.jobsTimer.Stop()
		}
		h.jobsMu.Unlock()
		// A manager turn on a stall is ended, not waited out.
		h.stalls.stop()
		// So is a public act being sent: its call ends, and what it wrote
		// about the act is waited for below.
		h.acts.stop()
		h.jobsBusy.Wait()
	}

	if h != nil {
		h.machinesMu.Lock()
		h.machinesClosed = true
		if h.machinesTimer != nil {
			h.machinesTimer.Stop()
		}
		h.machinesMu.Unlock()
	}
	if h != nil {
		h.closePresence()
	}
	if h != nil && h.watch != nil {
		h.watch.stop()
	}
}

// ServeHTTP checks the peer before routing, so even errors cannot reveal the
// floor to a remote caller without the host's access token or a live session.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r = h.bindPassiveRead(authRequest(h.withClient(r)))
	worker := workerPath(r.URL.Path)
	w.Header().Set("Cache-Control", "no-store")
	// A page from another site cannot open a WebSocket here, whatever it
	// carries: asked before anything reads a credential (upgrade_origin.go).
	if h.crossSiteUpgrade(r) {
		h.fail(w, http.StatusForbidden, crossSiteUpgradeWords)
		return
	}
	// A hosted chat's model call proves itself with the bearer minted for it
	// and has no sign-in, so it is answered before the sign-in below. False
	// unless hosted chats are turned on, which leaves every path as it was.
	if h.modelPath(r) {
		h.modelProxy(w, r)
		return
	}
	// A Factory service's model call and the runner's grants prove themselves
	// with a Factory credential and have no sign-in (factory_meter.go).
	if h.factoryMeterPath(r) {
		h.factoryMeter(w, r)
		return
	}
	if r.URL.Path == afiOAuthCallbackPath {
		h.afiOAuthCallback(w, r)
		return
	}
	if h.gitPath(r) {
		h.hostedGit(w, r)
		return
	}
	if h.config.Hosted != nil && h.config.Hosted.state != nil && r.URL.Path == hostedCanvasPath {
		h.hostedCanvasRequest(w, r)
		return
	}
	// The organization's server runner proves itself with the runner's
	// service access and has no sign-in (server_runner.go): its registration
	// and its jobs' git door.
	if h.jobGitPath(r) {
		h.jobGit(w, r)
		return
	}
	if h.serverRunnerAttach(r) {
		defer h.machineEvents()
		h.attachWorker(w, r)
		return
	}
	if markPreMutation(r) {
		w.Header().Set(api.PhaseHeader, api.PhasePreMutation)
	}
	// A caller who reached the factory over HTTPS is told to keep doing so.
	// Over plain HTTP the header means nothing and is not sent.
	if secureRequest(r) {
		w.Header().Set("Strict-Transport-Security", h.hsts())
	}
	if secret := bearer(r); !worker && strings.HasPrefix(secret, botTokenPrefix) {
		var ok bool
		r, ok = h.withBot(w, r, secret)
		if !ok {
			return
		}
	}
	if h.config.ServedBy == "app" && !worker && !h.floorToken(bearer(r)) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="factory"`)
		h.fail(w, http.StatusUnauthorized, "the app bearer token is required")
		return
	}
	if worker {
		var ok bool
		r, ok = h.authorizeWorker(w, r)
		if !ok {
			return
		}
	} else if r.URL.Path != "/access" && r.URL.Path != "/v1/factory-access" && r.URL.Path != "/v1/about" && r.URL.Path != "/v1/auth/password" && !passkeyOpenPath(r.URL.Path) && !h.allowed(r) {
		if h.authFailed(w, r) {
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="factory"`)
		// A secret that was sent and refused names why. A request with no
		// secret keeps the sentence that says how to sign in.
		if token := bearer(r); token != "" {
			h.refuseToken(w, token)
			return
		}
		h.fail(w, http.StatusUnauthorized, "a bearer access token or live session is required; open /access to enter the token")
		return
	}
	if h.authFailed(w, r) {
		return
	}
	if !worker && r.URL.Path != "/v1/about" && r.URL.Path != "/access" && r.URL.Path != "/v1/auth/device" && r.URL.Path != "/v1/auth/device/poll" && r.URL.Path != "/v1/auth/password" && !passkeyOpenPath(r.URL.Path) {
		if session, ok := h.credential(r); ok && session.tokenID != "" {
			for _, tok := range h.tokenRows() {
				if tok.ID == session.tokenID && (tok.AccessLink || tok.InvitedBy != "") {
					if session.profile == nil || session.githubToken == "" {
						h.fail(w, http.StatusUnauthorized, "Sign in with GitHub through an access link")
						return
					}
				}
			}
		}
	}
	if session, ok := h.credential(r); ok && session.profile != nil && !h.teamAllows(session.profile.Handle) {
		h.fail(w, http.StatusForbidden, teamHandleRefusal)
		return
	}
	if session, ok := h.credential(r); ok && session.profile != nil && !worker && !h.guestRouteAllowed(r) && h.isGuest(session.profile.Handle) {
		h.fail(w, http.StatusForbidden, guestRefusal)
		return
	}
	r = h.withMemberGitHub(r, worker)
	// Noncanonical paths are refused here so ServeMux cannot replace the JSON
	// contract with an HTML redirect that carries no factory identity.
	if r.URL.Path != path.Clean(r.URL.Path) {
		h.fail(w, http.StatusNotFound, api.EndpointNotFound)
		return
	}
	if worker || r.URL.Path == "/v1/workers/attach" || r.URL.Path == "/v1/runners/attach" {
		defer h.machineEvents()
	}
	// Settle missing or expired holds before reading job state, except on
	// doors explicitly registered to project the persisted state.
	if passiveReadOf(r) == nil {
		held, err := h.leases()
		if h.failed(w, err) {
			return
		}
		if !worker || h.workerSettleDue(workerSettleWindow(r.URL.Path)) {
			if worker && strings.HasSuffix(r.URL.Path, "/pull") && h.config.Store != nil {
				h.settleFloor(false, held, true)
			} else {
				h.settleJobs(r.Method == http.MethodPost, held)
			}
		}
	}
	if clientID := r.Header.Get(api.JobCreateClientIDHeader); clientID != "" &&
		r.Method == http.MethodPost && (r.URL.Path == "/v1/jobs" || r.URL.Path == "/v1/issues") {
		h.createJobWithClientID(w, r, clientID)
		return
	}
	h.idempotent(w, r)
}

// workerSettleEvery is how often a runner's requests settle the floor, and
// beatSettleEvery how often its beats alone do.
const (
	workerSettleEvery = time.Second
	beatSettleEvery   = 5 * time.Second
)

// workerSettleWindow is how long a runner's request at path may follow the last
// settle without settling again. A BEAT SETTLES AT MOST EVERY FIVE SECONDS:
// every held job's runner renews its lease every two seconds and says it is
// present, so at one second two holds settled the whole floor every second for
// as long as they were held, the biggest cost left in the seventh live run's
// idle engine once the pulls were quiet. A beat reports nothing, so nothing it
// brings is settled late; a report, a release or a pull that lands work still
// settles within a second, which is how Auto's publish follows its proof.
func workerSettleWindow(path string) time.Duration {
	if strings.HasSuffix(path, "/heartbeat") || path == "/v1/runners/presence" {
		return beatSettleEvery
	}
	return workerSettleEvery
}

// workerSettleDue says a runner's request settles the floor now. A SETTLE
// LISTS AND DEEP-COPIES EVERY JOB, and it ran before every request: each
// runner slot's pull and each heartbeat. Fifteen idle slots re-pull together
// every wait, so an idle machine decoded the whole floor fifteen times every
// thirty seconds to settle nothing. A runner's requests settle at most once per
// window ([workerSettleWindow]), so a deadline falls due on a runner's request
// at most that late; every request a person makes still settles first, and the
// job timer ([Handler.scheduleJobTimer]) settles at each deadline it knows.
func (h *Handler) workerSettleDue(every time.Duration) bool {
	now := h.clock()
	h.workerSettleMu.Lock()
	defer h.workerSettleMu.Unlock()
	if !h.workerSettled.IsZero() && now.Sub(h.workerSettled) < every && !now.Before(h.workerSettled) {
		return false
	}
	h.workerSettled = now
	return true
}

func (h *Handler) read(pattern string, handler http.HandlerFunc) {
	h.route(pattern, map[string]http.HandlerFunc{http.MethodGet: handler})
}

// routeMethod registers a method in the mux when two path patterns overlap.
func (h *Handler) routeMethod(method, pattern string, handler http.HandlerFunc) {
	h.mux.HandleFunc(method+" "+pattern, withRouteCaller(pattern, handler))
}

func withRouteCaller(pattern string, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ctx := githubcalls.WithCaller(r.Context(), r.Method+" "+pattern); ctx != r.Context() {
			r = r.WithContext(ctx)
		}
		handler(w, r)
	}
}

// route checks methods inside the mux so its automatic HTML errors never
// replace the JSON response or omit the factory's identity.
func (h *Handler) route(pattern string, methods map[string]http.HandlerFunc) {
	allowed := make([]string, 0, len(methods))
	for method := range methods {
		allowed = append(allowed, method)
	}
	sort.Strings(allowed)
	h.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if handler := methods[r.Method]; handler != nil {
			withRouteCaller(pattern, handler)(w, r)
			return
		}
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		h.fail(w, http.StatusMethodNotAllowed, "this endpoint accepts "+strings.Join(allowed, ", "))
	})
}

func (h *Handler) queue(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, h.seam.Load != nil) {
		return
	}
	s, err := h.seam.Load()
	if h.failed(w, err) {
		return
	}
	// THE WHOLE FLOOR, before any filter, is what a row's waiting_on is read
	// from: a job it waits on may be one this caller's view leaves out.
	byID := make(map[int]factory.Item, len(s.Items))
	for _, it := range s.Items {
		byID[it.ID] = it
	}
	handle, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	s, reason, whole := h.forViewer(r, s)
	// A REPOSITORY THAT IS OFF TAKES ITS JOBS OUT OF THE QUEUE, in every
	// state, and comes back with them when it is turned on (repo_off.go).
	sw, err := h.repoSwitch()
	if h.failed(w, err) {
		return
	}
	var positions map[int]int
	var weekJobSpend *api.WeekJobSpend
	if whole {
		// Spend already incurred still counts when the repository is off.
		weekJobSpend = recordedWeekJobSpend(s.Items, h.clock())
	}
	s = onlyOn(s, sw)
	s, _ = h.withPeople(r, s)
	if h.authFailed(w, r) {
		return
	}
	if whole {
		positions = lease.QueuePositions(s.Items)
	}
	performance, hasRecordedRuns, performanceTruncated := recordedPipelineRuns(s.Items)
	query := r.URL.Query().Get("q")
	match := factory.MatchAt(query, h.clock(), handle)
	items := make([]factory.Item, 0, len(s.Items))
	for _, it := range s.Items {
		if !match(it) {
			continue
		}
		if !factory.HasWord(query, "is:dismissed") && factory.IsDismissed(it, handle) {
			continue
		}
		items = append(items, it)
	}
	s.Items = items
	q := api.FromSnapshot(s, handle, h.clock())
	q.WeekJobSpend = weekJobSpend
	q.PipelinePerformance = performance
	q.PipelinePerformanceTruncated = performanceTruncated
	q.HasRecordedRuns = hasRecordedRuns
	if !whole && q.Desk != nil {
		for i := range q.Desk.Sources {
			q.Desk.Sources[i].Tried = time.Time{}
		}
	}
	if whole && h.mode() == api.FactoryTeam {
		if claim, err := tokens.LoadOperator(h.config.TokensPath); err == nil && claim.Login != "" {
			q.SetupClaim = &api.FactorySetupClaim{Login: claim.Login, ClaimedAt: claim.ClaimedAt}
		}
	}
	if whole && h.config.Store != nil {
		if hist, err := h.config.Store.RunHistory(); err == nil {
			q.FirstRunAt, q.FirstRunJob = hist.FirstRunAt, hist.FirstRunJob
			q.NeverRun = hist.NeverRun() && !hasRecordedRuns
		}
	}
	retention := h.retention()
	operator := h.mode() != api.FactorySolo && h.isOperator(r)
	issues := factory.IssueJobs(s.Items)
	for i := range q.Jobs {
		job := &q.Jobs[i]
		*job = h.withVersionKept(*job, retention, byID)
		job.QueuePosition = positions[job.ID]
		it := byID[job.ID]
		job.RouteRefusal = it.RouteRefused
		job.UnassignedIntake = unassignedIntake(it)
		if operator && i < len(issues) {
			api.AsOperator(&q.Jobs[i].Can, issues[i], handle)
		}
	}
	q.Factory = h.factory
	q.Mode = h.mode()
	if q.Mode != api.FactorySolo && !operator {
		h.markNeedsWorkstream(r, q.Repos)
	}
	if h.config.DefaultModel != nil {
		q.Model = strings.TrimSpace(h.config.DefaultModel())
	}
	if q.Mode == api.FactorySolo {
		for i := range q.Jobs {
			h.soloJob(&q.Jobs[i], s.Items[i], handle)
		}
	}
	h.modelsIn(q.Jobs, issues)
	h.authorHandlesIn(q.Jobs, issues)
	h.judgeProtected(r.Context(), s.Items, q.Jobs)
	h.nameTeamRequests(q.Jobs)
	q.Reason = reason
	if reason != "" {
		if q.Jobs == nil {
			q.Jobs = []api.Job{}
		}
		if q.Repos == nil {
			q.Repos = []api.Repo{}
		}
		if q.Strip == nil {
			q.Strip = []api.Cell{}
		}
	}
	// Held-by is stamped only onto jobs this caller can already see.
	// Machine counts and spent today are floor-wide, so a narrower view
	// leaves them at zero rather than describing hidden repositories.
	online, busy, err := h.applyPresence(q.Jobs)
	if h.failed(w, err) {
		return
	}
	if whole {
		q.Capacity.MachinesOnline, q.Capacity.Busy = online, busy
		if h.config.SpentToday != nil {
			q.Since.SpentToday = h.config.SpentToday()
		}
	}
	// One token lookup for the whole list. Presenting each job would otherwise
	// ask again, and the host's answer can start a process.
	r = h.withJobSight(h.rememberPickUp(h.rememberHostToken(r)))
	if h.githubNotConnected(r) {
		q.GitHub = api.GitHubNotConnected
	}
	held := false
	for i := range q.Jobs {
		was := q.Jobs[i].NeedsYou
		h.presentJob(r, &q.Jobs[i])
		held = held || (was != nil && q.Jobs[i].NeedsYou == nil)
	}
	// A stop its main agent holds leaves the needs-you groups with the cards
	// (api.PresentMainAgentHold).
	if held {
		api.RegroupNeedsYou(&q)
	}
	h.repoCheckouts(r.Context(), q.Repos)
	h.repoKeepers(q.Repos)
	h.repoBranchPrefixes(q.Repos)
	summarize := h.summaries(r)
	for _, job := range q.Jobs {
		if job.HeldBy != nil {
			summarize(q.People, job.HeldBy.Handle)
		}
	}
	writeJSONFrame(w, queueFrame(q))
}

func (h *Handler) job(w http.ResponseWriter, r *http.Request) {
	it, ok := h.findJob(w, r)
	if !ok {
		return
	}
	handle, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	jobs := []api.Job{h.withVersion(api.FromItem(it))}
	h.modelsIn(jobs, []factory.Item{it})
	h.authorHandlesIn(jobs, []factory.Item{it})
	h.nameTeamRequests(jobs)
	if h.config.CodeOwners != nil && len(itemFiles(it)) > 0 {
		rules, err := h.config.CodeOwners(r.Context(), itemRepo(it))
		if err == nil {
			jobs[0].Owners = factory.OwnersFor(rules, itemFiles(it))
		}
	}
	jobs[0].Can = api.CanFor(it, handle, h.clock())
	if h.mode() != api.FactorySolo && h.isOperator(r) {
		api.AsOperator(&jobs[0].Can, it, handle)
	}
	api.ForViewer(&jobs[0], it, handle)
	if h.mode() == api.FactorySolo {
		h.soloJob(&jobs[0], it, handle)
	}
	if _, _, err := h.applyPresence(jobs); h.failed(w, err) {
		return
	}
	// HOW A RUN GETS ITS CHECKOUT is said before anyone presses Start, in the
	// words the start itself would act on ([factory.Seam.CheckoutOf]), and
	// never as a path. A job that runs elsewhere has none to say.
	if h.seam.CheckoutOf != nil && !factory.RunsElsewhere(it) {
		state, _ := h.seam.CheckoutOf(r.Context(), it.Repo)
		jobs[0].Checkout = string(state)
	}
	h.presentJob(r, &jobs[0])
	jobs[0].Workstream = h.jobWorkstreamLink(r, it)
	// A job of a repository that is off stays readable, so a page already
	// open on it can say why it left the queue (repo_off.go).
	sw, err := h.repoSwitch()
	if h.failed(w, err) {
		return
	}
	if sw.OffJob(it) {
		offJob(&jobs[0])
		// A removed repository's finished job is history, not work waiting
		// for its repository: it does not say "turn it on in Repos".
		if sw.Removed(factory.RepoOf(it)) && factory.JobState(it) == api.StateDone {
			jobs[0].RepoOff = false
		}
	} else {
		jobs[0].Can.ProofSendBack = h.offersProofSendBack(r, it, handle)
		if (it.Failure != nil || run.LegacyQueuedHostedRetryStep(it) != "") &&
			(h.mode() == api.FactorySolo || it.Person() == factory.NormalizeHandle(handle)) {
			if route, refusal := h.jobRetryRoute(it); refusal == "" {
				jobs[0].RetryModels = route.models
			} else if h.config.FactoryMeter != nil {
				jobs[0].RetryModels = []string{}
			}
		}
	}
	h.write(w, http.StatusOK, struct {
		Factory api.Factory `json:"factory"`
		api.Job
	}{h.factory, jobs[0]})
}

// repoCheckouts says on each queue repository how a run of it gets its
// checkout, from the door every start asks ([factory.Seam.CheckoutOf]), so a
// repository with no jobs yet can be checked before its first Start. A seam
// that does not know its machine's checkouts leaves the word absent.
func (h *Handler) repoCheckouts(ctx context.Context, repos []api.Repo) {
	if h.seam.CheckoutOf == nil {
		return
	}
	for i := range repos {
		state, _ := h.seam.CheckoutOf(ctx, repos[i].Name)
		repos[i].CheckoutState = string(state)
	}
}

// findJob gives every job door the same id and existence checks, without
// guessing whether an untyped runner error meant a missing job.
func (h *Handler) findJob(w http.ResponseWriter, r *http.Request) (factory.Item, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if (err != nil || id <= 0) && !strings.Contains(r.PathValue("id"), "#") {
		h.fail(w, http.StatusUnprocessableEntity, "job id must be a positive integer")
		return factory.Item{}, false
	}
	var items []factory.Item
	if read := passiveReadOf(r); read != nil {
		items, err = read.jobs()
	} else {
		if !h.require(w, h.seam.Load != nil) {
			return factory.Item{}, false
		}
		var s factory.Snapshot
		s, err = h.seam.Load()
		items = s.Items
	}
	if h.failed(w, err) {
		return factory.Item{}, false
	}
	for _, it := range items {
		if factory.IsIssueJob(it) && (it.ID == id || factory.JobKey(it) == r.PathValue("id")) {
			// A hidden job is the same answer as a missing one, so the
			// caller cannot tell which repositories exist.
			visible := h.jobReadable(r, it)
			if h.authFailed(w, r) {
				return factory.Item{}, false
			}
			if !visible {
				break
			}
			return it, true
		}
	}
	h.fail(w, http.StatusNotFound, "job not found")
	return factory.Item{}, false
}

// Repository preserves the picker's facts with product names and JSON keys,
// rather than exposing the Go fields of factory.RepoInfo directly.
type Repository struct {
	Full    string    `json:"full"`
	Name    string    `json:"name"`
	Owner   string    `json:"owner"`
	Private bool      `json:"private"`
	Pushed  time.Time `json:"pushed"`
	Open    int       `json:"open"`
	// OpenIssues is open issues without pull requests, absent when unknown.
	OpenIssues *int   `json:"open_issues,omitempty"`
	Checkout   string `json:"checkout,omitempty"`
	// Language is GitHub's primary language for it, absent when none.
	Language string `json:"language,omitempty"`
}

func (h *Handler) repos(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, h.seam.Repos != nil) {
		return
	}
	refresh := r.URL.Query().Get("refresh")
	// The team inventory needs only watched rows. The picker still requests full discovery.
	watchedOnly := h.mode() == api.FactoryTeam && r.URL.Query().Get("watched") == "1"
	watched, available, readAt, err := h.readRepoList(r.Context(), refresh == "1" || refresh == "true", watchedOnly)
	if h.failed(w, err) {
		return
	}
	if watched == nil {
		watched = []string{}
	}
	if watchedOnly {
		on := make(map[string]bool, len(watched))
		for _, name := range watched {
			addRepoKey(on, name)
		}
		rows := make([]factory.RepoInfo, 0, len(watched))
		for _, repo := range available {
			if on[strings.ToLower(strings.TrimSpace(repo.Full))] {
				rows = append(rows, repo)
			}
		}
		available = rows
	}
	keys := append([]string{}, watched...)
	for _, repo := range available {
		keys = append(keys, repo.Full)
	}
	if sight, filter := h.repoSightBatched(r, keys, inventoryBatch); filter {
		allow := sight.allow
		watched = keepNames(watched, allow)
		next := make([]factory.RepoInfo, 0, len(available))
		for _, repo := range available {
			if allow[strings.ToLower(strings.TrimSpace(repo.Full))] {
				next = append(next, repo)
			}
		}
		available = next
	}
	if h.authFailed(w, r) {
		return
	}
	repos := make([]Repository, len(available))
	for i, repo := range available {
		repos[i] = Repository{Full: repo.Full, Name: repo.Name, Owner: repo.Owner, Private: repo.Private, Pushed: repo.Pushed,
			Open: repo.Open, OpenIssues: repo.OpenIssues, Checkout: repo.Dir, Language: repo.Language}
	}
	h.write(w, http.StatusOK, struct {
		Factory   api.Factory  `json:"factory"`
		Watched   []string     `json:"watched"`
		Available []Repository `json:"available"`
		ReadAt    time.Time    `json:"available_read_at,omitzero"`
	}{h.factory, watched, repos, readAt})
}

// splitRepo is the owner and name in the path. A slash inside either
// piece would be a second repository, so it is refused before any read.
func (h *Handler) splitRepo(w http.ResponseWriter, r *http.Request) (owner, repo string, ok bool) {
	owner, repo = r.PathValue("owner"), r.PathValue("repo")
	if strings.ContainsAny(owner+repo, "/\\") || owner == "." || owner == ".." || repo == "." || repo == ".." {
		h.fail(w, http.StatusUnprocessableEntity, "repository must be owner/name")
		return "", "", false
	}
	visible := h.repoVisible(r, owner+"/"+repo)
	if h.authFailed(w, r) {
		return "", "", false
	}
	if !visible {
		if h.githubVisibilityLimited(w, r) {
			return "", "", false
		}
		h.fail(w, http.StatusNotFound, "repository not found")
		return "", "", false
	}
	return owner, repo, true
}

func (h *Handler) pipeline(w http.ResponseWriter, r *http.Request) {
	owner, repo, ok := h.splitRepo(w, r)
	if !ok {
		return
	}
	if !h.require(w, h.seam.RecipeAt != nil) {
		return
	}
	recipe, problems, dir, err := h.seam.RecipeAt(owner + "/" + repo)
	// A failed file read is still a repository payload with its reason.
	if len(problems) == 0 && h.failed(w, err) {
		return
	}
	p, notes, ok := h.readPipeline(w, r, owner+"/"+repo, dir, recipe, problems)
	if !ok {
		return
	}
	p.StepStats, p.StepStatsDays = h.pipelineStepStats(r, owner+"/"+repo, h.clock()), api.StepStatsWindow
	if h.authFailed(w, r) {
		return
	}
	h.write(w, http.StatusOK, struct {
		Factory api.Factory `json:"factory"`
		api.Pipeline
		Problems []string `json:"problems"`
		Checkout string   `json:"checkout,omitempty"`
	}{h.factory, p, notes, dir})
}

func (h *Handler) link(r *http.Request) (factory.GitHubLink, error) {
	if h.seam.GitHub == nil {
		return factory.GitHubLink{}, nil
	}
	return h.seam.GitHub(r.Context())
}

func (h *Handler) github(w http.ResponseWriter, r *http.Request) {
	if err := h.retryReader(r); err != nil {
		problem := "The organization could not finish saving GitHub read access. Check server storage and open Sources again."
		if err == errReaderVerification {
			problem = errReaderVerification.Error()
		}
		h.write(w, http.StatusOK, map[string]any{"factory": h.factory, "via": factorygithub.ViaSharedApp, "app": githubAppView{Problem: problem}})
		return
	}
	link, err := h.link(r)
	// A CONFIGURED GITHUB APP IS ANSWERED EVEN WHILE GITHUB REFUSES IT: what is
	// wrong (not installed yet, a wrong key) is the answer's app.problem, so the
	// owner reads it instead of a failed page. With an App the link is the App's
	// own read ([factoryServerSeam]), so its error is the App's too; the
	// connection is the App's account, never a grant the server no longer uses.
	var app *githubAppView
	if a := factorygithub.ServerApp(); a != nil {
		info, appErr := a.Installation(r.Context())
		if appErr == nil {
			appErr = err
		}
		app = &githubAppView{AppInstallation: info}
		if appErr != nil {
			app.Problem = redact.Secrets(appErr.Error())
		}
		link, err = factory.GitHubLink{Login: info.Account, Via: factorygithub.ViaApp}, nil
	}
	grant, loadErr := factorygithub.LoadReadGrant(factorygithub.GrantPath(h.config.TokensPath))
	if h.failed(w, loadErr) {
		return
	}
	if app == nil && grant.ClientID != "" && link.Via != "env" && h.mode() == api.FactoryTeam {
		app = h.sharedAppView(r.Context(), grant)
		link, err = factory.GitHubLink{Login: grant.Login, Via: factorygithub.ViaSharedApp}, nil
	}
	if h.failed(w, err) {
		return
	}
	var grantedAt *time.Time
	if !grant.GrantedAt.IsZero() {
		grantedAt = &grant.GrantedAt
	}
	if app == nil && link.Login == "" && grant.Login != "" {
		link.Login, link.Via = grant.Login, "grant"
	}
	var every string
	if h.config.PollingEvery > 0 {
		every = h.config.PollingEvery.String()
	}
	canChange, serverPublishing := h.githubAccountFacts(r, grant)
	h.write(w, http.StatusOK, struct {
		Factory          api.Factory    `json:"factory"`
		Login            string         `json:"login"`
		Via              string         `json:"via"`
		CanChangeReader  bool           `json:"can_change_reader,omitempty"`
		ServerPublishing string         `json:"server_publishing,omitempty"`
		PollingEvery     string         `json:"polling_every,omitempty"`
		GrantedBy        string         `json:"granted_by,omitempty"`
		GrantedAt        *time.Time     `json:"granted_at,omitempty"`
		App              *githubAppView `json:"app,omitempty"`
	}{h.factory, link.Login, link.Via, canChange, serverPublishing, every, grant.Login, grantedAt, app})
}

// githubAppView is the organization's GitHub App as GET /v1/github says it:
// the installation's account and reach, where to change it, and what is wrong
// when GitHub refuses it.
type githubAppView struct {
	factorygithub.AppInstallation
	Problem string `json:"problem,omitempty"`
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	handle, err := h.callerHandle(r)
	if h.failed(w, err) {
		return
	}
	session, _ := h.credential(r)
	profile := api.Profile{Handle: handle, Scopes: []string{}}
	if session.profile != nil {
		profile = *session.profile
	}
	// Machines are this caller's own. Another handle is not listed; it
	// appears only as held_by on a job this caller can already see.
	machines, err := h.viewerMachines(h.machineOwners(r, handle))
	if h.failed(w, err) {
		return
	}
	takes, err := h.savedTakes(handle)
	if h.failed(w, err) {
		return
	}
	body := h.meBody(profile, session.id)
	if token := bearer(r); token != "" && h.workers != nil && h.workers.desk != nil {
		body.RunnerSessionBinding = h.workerSessionLive(registeredWorker{ParentSession: sessionHash(token), Worker: lease.Worker{Handle: profileHandle(session)}})
		if h.mode() == api.FactoryTeam {
			body.RunnerSessionBinding = body.RunnerSessionBinding && !h.config.OrganizationRunnersOnly
			body.PersonalFallback = body.RunnerSessionBinding
		}
	}
	// Only a credential that carries a GitHub-verified profile is a sign-in; a
	// script token, access-link secret or legacy dashboard session is not.
	// SignInKind says which way a person signed in; GitHubSignedIn is true only
	// for GitHub, so a password person is never said to have a GitHub sign-in.
	if session.profile != nil && session.profile.Handle != "" {
		body.SignInKind = personKind(*session.profile)
		body.GitHubSignedIn = body.SignInKind == signInGitHub
		if session.via != "" && body.SignInKind == signInPassword {
			body.SignInKind = session.via
		}
	}
	// What this factory is configured to do, said by the factory itself so a
	// client never probes a real GitHub device flow to find out.
	body.GitHubSignInAvailable = h.config.GitHubClientID != ""
	// An invitation can be redeemed with a password as well as with GitHub.
	body.InviteAvailable = (body.GitHubSignInAvailable || h.passwordsOn()) && h.config.TokensPath != ""
	body.Machines = machines
	body.Mode, body.Operator = h.mode(), h.isOperator(r)
	if body.Mode == api.FactoryTeam && h.operatorLogin(r) == "" {
		body.Operator = false
	}
	body.Runners, err = h.runnerList(r, handle)
	if h.failed(w, err) {
		return
	}
	body.TakesUnassigned = takes
	body.Teams = h.Membership().TeamsOf(handle)
	h.write(w, http.StatusOK, body)
}

// about is the join preview. It is the one /v1 read that does not require a
// token, and it names no job or repository.
func (h *Handler) about(w http.ResponseWriter, r *http.Request) {
	limited, resumes := h.githubLimited()
	var claimed *bool
	if h.mode() == api.FactoryTeam {
		claim, err := tokens.LoadOperator(h.config.TokensPath)
		if err == nil {
			hasOperator := claim.Login != ""
			claimed = &hasOperator
		}
	}
	h.write(w, http.StatusOK, struct {
		Factory       api.Factory `json:"factory"`
		Scheme        string      `json:"scheme"`
		Name          string      `json:"name"`
		CodeafVersion string      `json:"codeaf_version"`
		Contract      int         `json:"contract"`
		Needs         string      `json:"needs"`
		Access        string      `json:"access"`
		PollingEvery  string      `json:"polling_every,omitempty"`
		ServedBy      string      `json:"served_by"`
		// AccessCheckPost is optional and public: POST /v1/factory-access takes
		// verb "check", so a client need not put a link's secret in a URL.
		AccessCheckPost bool `json:"access_check_post"`
		// AccessDecline: POST /v1/factory-access takes verb "decline".
		AccessDecline bool `json:"access_decline"`
		// GitHubLimited is the sentence an app shows while GitHub's rate
		// limit is spent, and GitHubResumesAt is when it resets.
		GitHubLimited   string     `json:"github_limited,omitempty"`
		GitHubResumesAt *time.Time `json:"github_resumes_at,omitempty"`
		// SignIn is how a person may sign in, preferred first: "password",
		// "github". Absent from an older server, which means GitHub only.
		SignIn  []string `json:"sign_in"`
		Claimed *bool    `json:"claimed,omitempty"`
	}{h.factoryNow(), scheme(r), h.aboutName(), h.factoryNow().Version, api.Contract, h.needsWord(),
		h.accessMode(), h.pollingEvery(), h.servedBy(), true, true, limited, resumes, h.signInMethods(), claimed})
}

// githubLimited is the reason and reset time about carries while GitHub's
// rate limit is spent, and nothing otherwise.
func (h *Handler) githubLimited() (string, *time.Time) {
	if h.config.GitHubLimit == nil {
		return "", nil
	}
	until := h.config.GitHubLimit()
	if until.IsZero() || !h.now().Before(until) {
		return "", nil
	}
	return GitHubLimitedWords(until), &until
}

// GitHubLimitedWords is the one sentence that names a spent GitHub rate
// limit, in the factory's own log and on its about page.
func GitHubLimitedWords(until time.Time) string {
	return "GitHub is rate-limited until " + until.Local().Format("15:04") + "; the factory keeps serving and reads GitHub again then"
}

func (h *Handler) accessMode() string {
	switch h.config.Access {
	case "loopback", "token", "tailnet":
		return h.config.Access
	}
	if strings.TrimSpace(h.config.AccessToken) != "" {
		return "token"
	}
	if loopbackListen(h.config.Address) {
		return "loopback"
	}
	return "tailnet"
}

func (h *Handler) needsWord() string {
	switch h.config.Needs {
	case "token", "device", "none":
		return h.config.Needs
	}
	if h.accessMode() == "token" {
		return "token"
	}
	return "none"
}

func (h *Handler) servedBy() string {
	if s := strings.TrimSpace(h.config.ServedBy); s != "" {
		return s
	}
	if strings.TrimSpace(h.config.AccessToken) == "" && h.accessMode() == "loopback" {
		return "tui"
	}
	return "factory"
}

func (h *Handler) pollingEvery() string {
	if h.config.PollingEvery > 0 {
		return h.config.PollingEvery.String()
	}
	return ""
}

func (h *Handler) aboutName() string {
	return h.factoryNow().Name
}

func loopbackListen(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (h *Handler) require(w http.ResponseWriter, exists bool) bool {
	if !exists {
		h.fail(w, http.StatusNotImplemented, "this factory does not provide that read")
	}
	return exists
}

func (h *Handler) failed(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	status, reason := classify(err)
	h.refuse(w, status, err.Error(), reason, "", nil, "")
	return true
}

func (h *Handler) fail(w http.ResponseWriter, status int, words string) {
	h.refuse(w, status, words, reasonFor(status), "", nil, "")
}

// requestID is four random bytes, hex. Every error body carries one so a
// person can name the refusal they saw.
func requestID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(b[:])
}

// writeJSONFrame writes the exact preflighted bytes and the newline used by
// the ordinary JSON responder.
func writeJSONFrame(w http.ResponseWriter, raw []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if raw != nil {
		_, _ = w.Write(append(raw, '\n'))
	}
}

func (h *Handler) write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
