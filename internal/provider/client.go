package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/guard"
	lanes "github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/lane/control"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/paymentrefusal"
	"github.com/Agent-Field/codeaf/internal/trace"

	"github.com/Agent-Field/codeaf/internal/providerhttp"
)

// Config configures the adapter. It is deliberately the same shape the
// AgentField SDK client takes, plus the two resolvers that let the adapter
// decide a request's economics without ever performing I/O on the hot path —
// and minus generation controls: absent sampling and output parameters are
// omitted upstream and the provider's own defaults apply. Tool loops use the
// same guarded transport and preserve explicit caller options.
// It carries no attribution fields on purpose: who this binary reports itself
// as is a constant (attribution.go), and a config field for it is exactly how a
// caller ends up sending a different app — or none.
type Config struct {
	// SourceID identifies the configured service for usage classification when
	// its address alone cannot identify it, such as a remote Ollama runner.
	// It stays local; only a bounded routing category reaches telemetry.
	SourceID string
	APIKey   string
	BaseURL  string
	Model    string
	// Direct says this account is a connected service with one road rather than
	// a router with a set of serving lanes. It suppresses every lane preference,
	// sheet and probe at the transport boundary; a direct service must never be
	// asked for OpenRouter's endpoints document merely because another account
	// in the process uses it.
	Direct bool
	// KeyOptional is true only for a service such as a local Ollama runner that
	// explicitly accepts an empty key. The ordinary keyless client remains the
	// first-run state and refuses before the wire.
	KeyOptional bool
	// DropRefusedEffort lets a task or Factory client repair an explicit thinking refusal
	// without teaching other clients or processes on this home.
	DropRefusedEffort bool
	// BillingDoor is the person-facing name of a bound road. Empty is a service
	// with one road and preserves every older status line.
	BillingDoor string
	// Billing is what the bound road states about money: metered, included in
	// a plan, or nobody said ([BillingFact]). It is set ONLY by the config
	// door from the connected service's billing door, and every attempt that
	// goes out on this client's own road carries it (billingfact.go). The zero
	// value is unknown and is never read as included.
	Billing BillingFact
	// PlanOverflow is the separately billed road a paused subscription may use.
	// It is inert unless OverflowOnPlanPause is true, which is never the default.
	PlanOverflow        string
	PlanOverflowDoor    string
	OverflowOnPlanPause bool
	// Effort is the operator's own pin carried by the model value this client
	// was built from, such as `vendor/model:high`. It belongs to this client
	// rather than a context because one run holds several differently pinned
	// seats, and it outranks the run-wide economy; only an effort required for
	// one call's correctness wins over it. A router copies the pin to every
	// fallback model because the seat keeps doing the same job after a fallback.
	// Zero is the ordinary unpinned case, and the level is NEVER part of Model.
	Effort Effort
	// ReasoningDialect is which request field the endpoint reads a thinking
	// level from, declared by the connected service's row
	// ([modelsource.Source.Reasoning]). Zero is OpenRouter's unified
	// `reasoning` object and leaves every body exactly as it was; the one
	// other dialect is written by wire.go's [reasoningEffortFor].
	ReasoningDialect modelsource.ReasoningDialect
	Timeout          time.Duration

	// RouteGate, when set, is asked before every body this client sends, with
	// the model the body names and the call's tag ([WithCallTag]); an error
	// is the call's answer and nothing is sent. It is how a session keeps
	// EVERY road — a helper, a child's loop, a road that carries a client of
	// its own — off a route its route health says will not answer, at the one
	// door every body passes, rather than caller by caller.
	RouteGate func(ctx context.Context, model, tag string) error
	// SupportsParameter answers "does this model accept this request field?"
	// from data already in memory. It must not block or perform I/O; an unknown
	// answer is reported by returning known=false, never by waiting.
	SupportsParameter func(model, parameter string) (bool, bool)

	// ReasoningProfile answers what the provider published about a model's
	// thinking pass — whether it can be turned off, and which effort words the
	// model takes — from data already in memory, under the same contract as
	// SupportsParameter: never blocks, and an unknown is known=false. It is
	// the authority thinking.go reads first; the quirks memo is what stands in
	// when it is silent.
	ReasoningProfile func(model string) (ReasoningProfile, bool)

	// Routing says how this client asks the router to choose among the
	// endpoints serving one model (velocity.go). NIL IS NOBODY'S CHOICE, not a
	// choice of latency: the adapter then decides per request from who is
	// waiting on it, so a caller that has never heard of the row still chases
	// speed on a person's own turn and price on an errand. A caller that HAS
	// heard of it hands down the resolved setting rather than a path to it, and
	// that setting wins over everything.
	Routing RoutingSource

	// ModelPrice is the model's OWN published list price, per token in US
	// dollars, from rows already in memory. It is what the latency ask's price
	// ceiling is derived from (velocity.go's latencyPriceCeiling), and like
	// SupportsParameter it must not block or perform I/O: a catalog that has not
	// resolved answers known=false, which sends no ceiling at all.
	//
	// known=false is the ONLY way to say "no price". A published zero is a real
	// figure — the free variants a router carries — and must not be reported as
	// unknown.
	ModelPrice func(model string) (prompt, completion float64, known bool)

	// PricedID is the id whose endpoint listing publishes model's rates: a
	// floating alias lists no endpoints of its own and is priced as its alias
	// target ([catalog.Catalog.PricedID]). Nil, or an id it cannot resolve,
	// prices the model as written. It must not block or perform I/O. Only the
	// quote reads it; the request still names the model as configured.
	PricedID func(model string) string

	// Fallbacks are the models to try, in order, when no endpoint serving the
	// configured one will accept the request's shape (endpoints.go). It is the
	// operator's own list and it wins outright over any inference; empty is the
	// ordinary case and means the catalog is asked instead.
	Fallbacks []string

	// NearestModels answers "what else could have taken this conversation?" from
	// data already in memory, and is consulted ONLY when Fallbacks is empty. Like
	// SupportsParameter it must not block or perform I/O — a catalog that has not
	// resolved answers nil, which is one more way of not knowing rather than a
	// reason to wait on the one path where somebody is already watching a failure.
	NearestModels func(model string) []string

	// HTTPClient is optional. Connected services may use it to adapt their wire
	// protocol, and tests use the same seam to keep requests deterministic.
	HTTPClient *http.Client
	// SingleSendTransport is the caller's declaration that HTTPClient's
	// transport sends exactly once per Do — no internal retry, replay or
	// redirect following of its own. Without it a custom HTTPClient is refused
	// when an actual-attempt observer is installed (attemptobserver.go), because
	// one counted Do could then be several paid sends.
	SingleSendTransport bool

	// These limits are set only by CompleteQuotedText.
	quotedTariff *maxPrice
	quotedTokens int
}

// PricedModel is the id whose endpoint listing prices model, through
// [Config.PricedID] when one is set and as written otherwise.
func (c Config) PricedModel(model string) string {
	if c.PricedID == nil {
		return model
	}
	return c.PricedID(model)
}

// Client is codeaf's model adapter. It satisfies the harness's LoopClient and
// TextStreamer interfaces structurally, so nothing above it knows a wire
// format, and it owns the only outbound provider path in the process.
type Client struct {
	// Unsupported stream-usage options are remembered per endpoint, never per model.
	streamUsageUnsupported sync.Map
	// A task's refusal is local to this client and never enters persisted quirks.
	refusedEffort sync.Map
	config        Config
	http          *http.Client
	// stream is the same client with the total deadline removed. A streamed
	// answer is bounded by silence, not by duration — see send.
	stream *http.Client
	// keyMu guards the field under it, which is the only part of the
	// adapter that changes after construction: a key can arrive mid-session
	// ([Client.SetAPIKey]) while a request on another goroutine is being
	// encoded.
	keyMu sync.RWMutex
	// apiKey is the bearer every request carries, read per request rather than
	// out of config so that a key handed over after construction reaches the
	// very next call. Empty is a client that cannot send yet ([ErrNoAPIKey]).
	apiKey string
	// wait is the retry backoff, seamed exactly like the media client's video
	// poll: production sleeps, tests record what would have been slept and
	// return, so how long a retry waits is assertable without waiting.
	wait func(context.Context, time.Duration) error
	// Connection recovery is shared by calls on this adapter, but each caller
	// retains its own cancellation and deadline. The probe seam is test-only.
	connection      connectionGate
	connectionProbe func(context.Context, string) error
	// receipts is the bounded hand-off for calls whose stream ended without a
	// usage block. It is drained by a small pool started lazily for this client,
	// so a client nobody arms for reconciliation pays no goroutine for it.
	receipts chan receiptWork
	// receiptMu protects worker admission and retirement so an idle client
	// retains no goroutine, and later receipts can start workers again.
	receiptMu      sync.Mutex
	receiptRunning int
	// velocity is what this process has measured about the endpoints serving
	// its models (velocity.go). It is consulted by the encoder immediately
	// before a send and written the moment an answer completes.
	velocity *velocityLedger
	// pins is which endpoint holds each prompt lineage's cache (affinity.go).
	// It is read at the same moment the velocity ledger is — encode time — and
	// written from the same answers, and the two never disagree: a lane the
	// velocity ledger refuses drops its pin rather than being asked for again.
	pins *endpointPins
	// sessionID is the fallback conversation identity for a service that
	// requires one on every request (requiresGoPlanSession). The request's
	// cache lineage is used when it has one, which is the ordinary session
	// path; this keeps an auxiliary call from failing on a service whose
	// listing and wire both refuse a request with no session.
	sessionID string
	// now is the clock those measurements are taken against, seamed like wait
	// so a test can state a two-second first token without waiting two seconds.
	now func() time.Time
	// withdrawn is which models this client has been told the router does not
	// carry (withdrawn.go). It is beside `encodes` for the same reason: a fact
	// about one router and one account, over the span of one conversation.
	withdrawn withdrawnMemo
	// toolless is which models this client has said it sends no tools to
	// (toolless.go).
	toolless toollessMemo
	// encodes is what this client already knows its transcript and its tool
	// block serialize to (memo.go). It changes nothing about the bytes and is
	// carried per client because a transcript belongs to a conversation.
	encodes encodeMemo
	// unstreamable is this endpoint admitting, from the wire, that it does not
	// speak server-sent events: a gateway that took `stream: true` and answered
	// one whole JSON completion anyway. It is set once, from what actually
	// happened.
	//
	// IT CHANGES THE TRANSPORT AND NEVER THE REQUEST. The bytes on the wire stay
	// byte-identical call to call — that determinism is a law of this adapter and
	// a memo that rewrote the body would break it — and what the memo buys is the
	// only thing worth buying: an endpoint that generates the whole answer before
	// it sends a header must not be read through the streaming transport, whose
	// header deadline would then be a deadline on the generation. Such a call is
	// bounded in total instead, by [adaptiveCompletionTimeout], because a total
	// deadline is the only bound an answer with no inside can have.
	//
	// It is a fact about the BASE URL rather than about a model, which is why it
	// lives on the client and not in the velocity ledger.
	unstreamable atomic.Bool
	// prefSent is whether any request from this client has really carried a
	// routing preference, which is what makes a later answer with no lane
	// information EVIDENCE about the base rather than a fact about a request
	// that never asked (prefcarry.go's [Client.prefWentOut]).
	prefSent atomic.Bool
}

// ErrNoAPIKey is what a request meets on a client built without a key and not
// yet handed one ([Client.SetAPIKey]). It is a value so the session can name the
// state to a person in its own words rather than matching a sentence.
var ErrNoAPIKey = errors.New("no API key: this session has not been given one yet")

// requestSessionSeq makes the fallback identity of two clients built in the
// same nanosecond distinct.
var requestSessionSeq atomic.Uint64

// NewClient builds the adapter. It performs no network request.
//
// A CLIENT MAY BE BUILT WITHOUT A KEY. The chat surface opens on a profile with
// nothing in it and asks for the key on its first screen (internal/tui3's
// firstrun.go), so the session — and this adapter under it — has to exist
// before the key does. Every request refuses with [ErrNoAPIKey] until
// [Client.SetAPIKey] lands one; nothing is sent with an empty bearer. The other
// three fields are still required: they have defaults and a caller with none
// is a caller with a bug.
func NewClient(config Config) (*Client, error) {
	if strings.TrimSpace(config.BaseURL) == "" {
		return nil, errors.New("provider base URL is required")
	}
	if strings.TrimSpace(config.Model) == "" {
		return nil, errors.New("provider model is required")
	}
	if config.Timeout < 0 {
		return nil, errors.New("provider timeout must not be negative")
	}
	httpClient, streamClient := config.HTTPClient, config.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Transport: SharedTransport(), Timeout: config.Timeout, CheckRedirect: providerhttp.CheckRedirect}
		streamClient = &http.Client{Transport: streamTransport(), CheckRedirect: providerhttp.CheckRedirect}
	}
	httpClient, streamClient = providerhttp.Clone(httpClient), providerhttp.Clone(streamClient)
	client := &Client{
		config:    config,
		http:      httpClient,
		stream:    streamClient,
		wait:      waitContext,
		receipts:  make(chan receiptWork, receiptQueueDepth),
		velocity:  sharedVelocity,
		pins:      sharedPins,
		sessionID: fmt.Sprintf("codeaf-%x-%x", time.Now().UnixNano(), requestSessionSeq.Add(1)),
		now:       time.Now,
	}
	if err := client.SetAPIKey(config.APIKey); err != nil {
		return nil, err
	}
	// AND THE LANE SHEET LEARNS WHERE THE ROUTER IS, here and nowhere else
	// (lanes.go). It opens no connection: it hands `internal/lane` the base, the
	// bearer and the one thing that package may not own, and the fetching is a
	// beat the session starts and stops. A connected direct service is explicitly
	// absent from this process-wide seam because it has no sheet to read.
	if !config.Direct {
		client.wireLaneSheet()
	}
	return client, nil
}

// SetAPIKey hands the adapter the key its requests ride from now on: the one a
// person pasted on the first-run screen or into the settings row, arriving
// while this client is already the conversation's.
//
// Requests read the current key under the lock. Already encoded requests keep
// their bearer; the next request uses the replacement.
func (c *Client) SetAPIKey(key string) error {
	c.keyMu.Lock()
	defer c.keyMu.Unlock()
	c.apiKey = strings.TrimSpace(key)
	return nil
}

// apiKeyNow is the key the next request carries, or "" with [ErrNoAPIKey].
func (c *Client) apiKeyNow() (string, error) {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	if c.apiKey == "" && !c.config.KeyOptional {
		return "", ErrNoAPIKey
	}
	return c.apiKey, nil
}

// Model reports the adapter's default model slug.
func (c *Client) Model() string { return c.config.Model }

// OwnsToolLoop tells the harness that this client's transport is harness-owned,
// so the bounded safe loop — horizon compaction, stall detection, the tool
// membrane — drives it rather than a provider-side loop.
func (c *Client) OwnsToolLoop() bool { return true }

// ExecuteToolCallLoop satisfies the harness's LoopClient interface. codeaf
// ordinarily drives its own loop against this adapter, so this is a contract
// detail rather than the live chat path, but remains a reachable request path.
//
// All endpoints use this adapter's guarded transport; the SDK's internal
// client has no HTTP-client injection seam and cannot enforce this boundary.
func (c *Client) ExecuteToolCallLoop(
	ctx context.Context,
	messages []ai.Message,
	tools []ai.ToolDefinition,
	config ai.ToolCallConfig,
	call ai.CallFunc,
	options ...ai.Option,
) (*ai.Response, *ai.ToolCallTrace, error) {
	// Plain compatible endpoints retain their observer coverage boundary even
	// though their loops now use this adapter's guarded transport.
	if !c.shippedRouterHint() && !c.config.Direct && !c.config.KeyOptional {
		if err := refuseObserved(ctx, SurfaceToolLoop); err != nil {
			return nil, nil, err
		}
	}
	// The SDK has no HTTP-client injection seam. Every loop must use this
	// adapter's guarded transport, including custom OpenAI-compatible services.
	return c.executeOwnToolCallLoop(ctx, messages, tools, config, call, options...)
}

// maxResponseBytes bounds what one completion may be believed to be. A
// completion is text and a cap this far above any real answer changes nothing
// about a working provider; what it removes is the unbounded case, where a
// misrouted endpoint streaming something else entirely is read into memory in
// full before anyone looks at it.
const maxResponseBytes = 64 << 20

type fixedOutputLimitKey struct{}

// WithFixedOutputLimit makes max_tokens include reasoning. A metered call
// cannot enlarge or drop the limit, or buy another reply after hitting it.
func WithFixedOutputLimit(ctx context.Context) context.Context {
	return context.WithValue(ctx, fixedOutputLimitKey{}, true)
}

func fixedOutputLimit(ctx context.Context) bool {
	fixed, _ := ctx.Value(fixedOutputLimitKey{}).(bool)
	return fixed
}

type callKnobs struct {
	fixedOutput   bool
	quotedPrice   *maxPrice
	quotedAttempt *bool
	cacheKey      string
	transient     bool
	effort        effortRequest
	// affordable caps the one resend after a payment refusal. Zero is no cap.
	affordable int
	// role is WHO this call is being made for ([lane.Role]), resolved from the
	// context once here for [callKnobs.intent]'s reason: it is a fact about the
	// CALLER, it cannot change between the top of the call and the encode, and
	// the encoder has no context to ask.
	//
	// IT IS CARRIED WHOLE AND NEVER FLATTENED. The role table declares how long
	// this kind of call waits, whether anybody is sitting in front of it and
	// whether anybody reads its stream, and the chooser derives its whole
	// policy from those columns (internal/lane's rolePatience). A field here
	// holding one of them would be a second table to keep in step with the
	// first. [callKnobs.intent] remains beside it because `provider.sort` is
	// built from it, and it is already a READING of the role rather than a
	// second opinion (roles.go's roleIntent).
	role lanes.Role
	// intent is whether a person is waiting on this call (velocity.go). It is
	// resolved once here, at the top of the call, rather than at encode time,
	// because it is a fact about the CALLER and cannot change between the two.
	intent RoutingIntent
	// lambda is what a second is worth to whoever is waiting on this call, in
	// seconds per dollar, and whether the call site said (lanes.go). It is
	// resolved here with the intent because it is the same kind of fact about
	// the same caller.
	lambda secondsPerDollar
	// horizon is roughly how many more calls the work this call belongs to
	// expects to make. It sizes exploration and nothing else (lanes.go).
	horizon int
	// relaxed is what this encode has been told to leave off the body, set only
	// by the endpoint-refusal chain (endpoints.go). Zero on every ordinary call,
	// which is what keeps a healthy request byte-for-byte what it always was.
	relaxed relaxSet
	// reasoning is aligned with the request's messages. It stays outside the SDK
	// values because ai.Message has no reasoning fields of its own.
	reasoning     []MessageReasoning
	contextBudget ContextBudget
	// noProvider removes the routing preferences from this encode. It is set
	// by one caller: the single widened retry that asks
	// whether a base's 400 was about the field at all (endpoints.go's
	// [Client.widenPastTheUncarriedPreference], issue #433).
	//
	// IT IS NOT A LADDER RUNG. [relaxEndpointFilter] takes off everything that
	// can EXCLUDE an endpoint and leaves the sort word, which is the right rung
	// when the question is which machine can serve a shape. Here the question is
	// whether the base understands the field, so the field has to be gone —
	// otherwise the retry asks the same question again and its answer means
	// nothing.
	noProvider bool
	// hedgeLane is the one lane this request must go to, set only on the second
	// request of a hedged pair (hedge.go). Empty on every ordinary call, which
	// is what keeps a healthy request byte-for-byte what it always was.
	hedgeLane string
	// laneChoice is the lane preference THIS CALL was decided on, drawn once by
	// [Client.withLaneChoice] and read by everything under it: the encoder that
	// writes `provider.order`, the plan that says what to do when the send fails
	// ([requestSet]), and the watch that decides whether to hedge.
	//
	// NIL IS A CALL THAT DECIDED TO PREFER NOTHING — no belief, no pin, routing
	// off, a base that does not carry the field — and the request goes out shaped
	// exactly as it was before this package existed. It is NOT an invitation to
	// decide again further down: the encoder used to do that on any call the
	// streamed door had not stamped, which gave one call as many sets of machines
	// as it had attempts (lanes.go's [Client.applyLaneChoice]).
	laneChoice *lanes.Choice
	// order is the caller's own ranking of a router's machines
	// ([WithProviderOrder]); nil leaves the ranking to the ledger.
	order *providerOrder
	// refused is every machine that has already said no to THIS CALL, and it is
	// what makes each attempt a different request rather than the same one
	// (retry.go's [refusedHere]). It is a pointer for the reason trace is: the
	// knobs travel by value through the repair, relax and ladder chains, and
	// "who has already refused this call" must not be copied along the way.
	//
	// NIL IS A CALLER THAT COMPOSED ITS OWN BYTES — the document path posts a
	// multipart form rather than a completion, so there is nothing for the
	// encoder to write again and its body is kept exactly as it was handed over.
	refused *refusedHere
	// retryAvoid is the lanes a RETRY of this call must not re-ask, named by the
	// layer that owns the retry (retryavoid.go). It is read off the context once
	// here, beside intent and the cache key, because it is a fact about the CALL
	// and cannot change between the top of the call and an encode.
	//
	// IT IS NOT [refusedHere] AND IT IS NOT THE LEDGER. The refused set is this
	// call's own memory of who said no to it, gathered on the way; the ledger is
	// what the process believes about a machine, on its own cooldown. This list
	// is the CALLER'S instruction — the lanes an earlier attempt of the same
	// retry loop failed on, which this fresh call would otherwise walk straight
	// back into. It is empty on every first call, which is what keeps a healthy
	// request byte-for-byte what it always was.
	retryAvoid []string
	// trace is what ONE CALL accumulates on its way to an answer — how many
	// times it went out, what its refusals taught, the body it last carried —
	// for the model-call log (calllog.go). It is a pointer because the knobs
	// travel by value through the repair and relax chains, and the fact the
	// completed record needs is the count across all of them.
	trace *callTrace
	// seed is the sampling seed the caller asked for ([WithSeed]); nil sends none.
	seed *int64
}

// carriesTheDemand reports whether the body THIS attempt encodes still asks for
// one named machine — whether `provider.only` is going out at all.
//
// IT IS ASKED OF THE KNOBS AND ANSWERED FROM THE TWO THINGS THAT TAKE THE FIELD
// OFF, so that the log and the encoder cannot disagree about a request that has
// already travelled: [relaxEndpointFilter] is the rung that drops every
// membership restriction (velocity.go's [relaxedPreferences]) and [noProvider]
// is the one encode that sends no preference object at all.
func (k callKnobs) carriesTheDemand() bool {
	return !k.noProvider && !k.relaxed.has(relaxEndpointFilter)
}

func knobsFrom(ctx context.Context) callKnobs {
	knobs := callKnobs{
		fixedOutput:   fixedOutputLimit(ctx),
		cacheKey:      CacheKeyFrom(ctx),
		transient:     transientMessages(ctx),
		effort:        effortFrom(ctx),
		role:          RoleFrom(ctx),
		intent:        routingIntentFrom(ctx),
		lambda:        valueOfTimeFrom(ctx),
		horizon:       callHorizonFrom(ctx),
		hedgeLane:     hedgeLaneFrom(ctx),
		reasoning:     MessageReasoningFrom(ctx),
		contextBudget: contextBudgetFrom(ctx),
		refused:       &refusedHere{},
		retryAvoid:    RetryAvoidFrom(ctx),
		trace:         newCallTrace(),
		seed:          seedFrom(ctx),
		order:         providerOrderFrom(ctx),
	}
	// The choice this call was already made on, if it was. See
	// [Client.withLaneChoice]: it is carried rather than recomputed because it
	// is a sampled decision and two draws are two different answers.
	if choice, made := laneChoiceFromContext(ctx); made {
		knobs.laneChoice = &choice
	}
	return knobs
}

// modelFor names the model a request will actually run against: the one the
// router pinned, or the adapter's own default when nothing pinned one.
func (c *Client) modelFor(request *ai.Request) string {
	if model := strings.TrimSpace(request.Model); model != "" {
		return model
	}
	return c.config.Model
}

// sendShaped is the whole of what this adapter does to make one request land:
// the self-repairable 400s below, and then the endpoint refusals above them.
//
// The two are separate passes because they are different mistakes. A repairable
// 400 is a knob the adapter guessed wrong about and can simply stop sending,
// once, silently, at no cost to anybody. A refusal — "no endpoints found that
// can handle the requested parameters" — is the request's whole SHAPE being
// unservable, and the answer to it is a narrated ladder the person watches
// (endpoints.go), because every rung of it takes away something they may care
// about having sent.
//
// And a third thing, which is not about the request's shape at all: a provider
// that paced this call until its patience ran out. That call has no answer and
// no shape to fix, so the only door left is another model — the same chain,
// through [Client.recoverFromPacing], which hands the error straight back when
// there is no chain to walk.
//
// IT IS ALSO WHERE A FAILED REQUEST LETS GO OF ITS ENDPOINT. Every way a send
// can fail passes through here exactly once — a transport error, a 4xx, a 5xx,
// a refusal the ladder could not repair — and a lineage pinned to an endpoint
// that just failed it moves (affinity.go's releaseEndpoint). The check is on the
// way out rather than at each return so that no future rung can be added past
// it and quietly keep a dead pin.
func (c *Client) sendShaped(ctx context.Context, request *ai.Request, knobs callKnobs, stream bool) (*http.Response, error) {
	// AND THE MODEL IS WRITTEN DOWN BEFORE THE REQUEST LEAVES. This is the one
	// door every send passes through, and since the adapter stopped changing the
	// model (endpoints.go) every attempt below this line is on the model named
	// here — so the record is exact. What reads it is the layer that owns the one
	// remaining model hop, which used to index a chain blind (modelstried.go).
	model := c.modelFor(request)
	// AND THE CALL'S ONE BUDGET IS STAMPED HERE, ON THE ONE DOOR EVERY SEND
	// PASSES THROUGH (dispatch.go's [Client.dispatchPlan]).
	//
	// IT MUST BE ABOVE THE RECOVERIES AND NOT INSIDE THEM. A repaired 400, a
	// retired pin, a widened preference and every rung of the relaxation ladder
	// all come back through [Client.send] with a new body, and each of them
	// building a plan of its own would be a call whose deadline restarted every
	// time it recovered from anything — which is the product this wave deleted,
	// wearing one name. A race has already stamped its own (hedge.go), and every
	// arm of it inherits that one deadline and that one list of moves.
	if _, held := callPlanFrom(ctx); !held {
		ctx = withCallPlan(ctx, c.stretchPlan(lanes.PlanFor(lanes.Choice{}, lanes.Pace{}, RoleFrom(ctx), dispatchNow())))
	}
	// AND THE CALL'S ONE LANE CHOICE IS STAMPED BESIDE ITS ONE BUDGET, ON THE
	// SAME DOOR AND FOR THE SAME REASON (lanes.go's [Client.withLaneChoice]).
	//
	// A CHOICE IS A SAMPLED DECISION, so a call that draws one per encode is a
	// call whose plan, whose watch and whose body can each be about a different
	// set of machines. The streamed door asks for it earlier, because the watch
	// needs it before the first byte leaves; every OTHER road to the wire — the
	// raw channel door [Client.StreamComplete] rides, and whatever is written
	// next — reaches it here, once, and the ask is idempotent so the streamed
	// call is handed back its own.
	//
	// THE KNOBS ARE RE-READ RATHER THAN REBUILT. They arrived resolved from the
	// caller's context and carry this call's refusal set and its trace; a second
	// [knobsFrom] would hand the loop below a fresh trace and lose the attempts
	// already counted against it.
	ctx = c.withLaneChoice(ctx, request)
	if knobs.laneChoice == nil {
		if choice, made := laneChoiceFromContext(ctx); made {
			knobs.laneChoice = &choice
		}
	}
	// AND A MODEL THIS PROCESS HAS ALREADY BEEN TOLD THE ROUTER DOES NOT CARRY IS
	// NOT SENT AT ALL (withdrawn.go). The router answered for itself the first
	// time; sending again buys the identical 404 and, worse, a whole shape ladder
	// climbed on a request no shape can rescue — three start rows thirty
	// milliseconds apart, measured on 2026-09-10 22:39, every turn. The refusal is
	// handed back with the mark on it, so one verdict is read from one call site
	// and the move is the one move there is.
	if c.WithdrawnModel(model) {
		return nil, withdrawnRefusal(model)
	}
	noteModelTried(ctx, model)
	// A MODEL THE CATALOG SAYS TAKES NO TOOLS IS SENT NONE (toolless.go), before
	// any body is encoded, so the size check measures what really goes out.
	knobs = c.leaveOffTools(ctx, model, knobs, len(request.Tools) > 0)
	response, err := c.sendRecovered(ctx, request, knobs, stream)
	// AN ANSWER MEANS IT IS CARRIED AGAIN. A memo nothing clears takes a model
	// away for the life of the process on the strength of one bad minute.
	if err == nil && response != nil && response.StatusCode < 400 {
		c.withdrawn.carriedAgain(model)
	}
	if err != nil || (response != nil && response.StatusCode >= 400) {
		c.releaseEndpoint(ctx, model)
	}
	return response, err
}

// sendRecovered is sendShaped's two recovery passes — the repairable 400s and
// the endpoint-refusal ladder — with nothing said about pins.
func (c *Client) sendRecovered(ctx context.Context, request *ai.Request, knobs callKnobs, stream bool) (*http.Response, error) {
	// The moment the call really left, kept because the ONE recovery below that
	// answers a refusal by sending a different request has to write the refused
	// one down first (calllog.go's logNow, and [Client.widenPastTheRetiredPin]).
	began := logNow()
	// THE RACE'S OWN LADDER ARM SKIPS STRAIGHT TO THE LADDER (hedge.go's
	// [hedgeRace.exhausted]). The request as it stands has already been refused
	// by the arm that deferred it, so sending it again would pay the same 404 to
	// learn nothing; what is owed is the climb.
	if first, owed := ladderOwedFrom(ctx); owed && knobs.quotedPrice == nil {
		return c.recoverFromRefusal(ctx, request, knobs, stream, first)
	}
	response, err := c.sendRepaired(ctx, request, knobs, stream)
	if knobs.quotedPrice != nil {
		return response, err
	}
	if err != nil {
		// AND IT TRAVELS BACK WHOLE. A 429 the attempt loop ran out of patience
		// on used to be answered here by walking the fallback models, silently,
		// on a budget nobody above could see (endpoints.go's deleted
		// recoverFromPacing). The layer that owns the turn owns the model.
		return nil, err
	}
	// Simple routing has no hard parameter filter. The router can send a tool
	// request to a tool-less endpoint with a smaller window than local sizing
	// used. Re-send once before the conversation pays for a summary; a second
	// overflow goes to its usual recovery owner without another loop. ONLY A
	// ROUTER CAN ANSWER A RESEND FROM ANOTHER ENDPOINT: a direct base is the one
	// endpoint, and resending it the same request would pay a refusal twice.
	if response != nil && endpointRefusalStatus(response.StatusCode) && knobs.contextBudget.Window > 0 && !c.config.Direct && c.baseServesLanes() {
		peek, readErr := io.ReadAll(io.LimitReader(response.Body, maxErrorPeek))
		if readErr == nil {
			prefs := refusedWirePreferences(response)
			choice, chosen := laneChoiceFromContext(ctx)
			if failure, ok := RefusalFrom(apiError(response.StatusCode, peek)); ok && failure.Overflow && failure.FromUpstream() &&
				failure.ContextLimit > 0 && failure.ContextLimit < c.servingWindow(c.modelFor(request), prefs, knobs.contextBudget.Window, len(request.Tools) > 0) {
				if prefs != nil && len(prefs.Only) == 1 || chosen && choice.Pinned && len(choice.Only) == 1 {
					c.rememberContextLimit(c.modelFor(request), failure)
					response.Body = rewound(peek, response.Body)
					return response, nil
				}
				c.record(recordFacts{ctx: ctx, request: request, knobs: knobs, stream: stream,
					attempt: c.attemptsSoFar(knobs), began: began, status: response.StatusCode,
					err: apiError(response.StatusCode, peek), responseBody: peek})
				response.Body.Close()
				retried, retryErr := c.sendRepaired(ctx, request, knobs, stream)
				c.rememberContextLimit(c.modelFor(request), failure)
				if retryErr != nil {
					return nil, retryErr
				}
				response = retried
			} else {
				response.Body = rewound(peek, response.Body)
			}
		} else {
			response.Body = rewound(peek, response.Body)
		}
	}
	if !endpointRefusalStatus(response.StatusCode) {
		return response, nil
	}
	model := c.modelFor(request)
	peek, readErr := io.ReadAll(io.LimitReader(response.Body, maxErrorPeek))
	// The reasoning repair has already had its one attempt. A persistent
	// capability refusal cannot be cured by widening endpoint preferences.
	if readErr == nil && response.StatusCode == http.StatusBadRequest && refusesReasoning(peek) {
		response.Body = rewound(peek, response.Body)
		return response, nil
	}
	// WHETHER THE BASE UNDERSTANDS THE `provider` FIELD AT ALL IS ASKED BEFORE
	// ANYTHING ELSE (#433), because until it is answered nothing below this line
	// is reading the right refusal. It is a QUESTION here and an answer only
	// after the retry: the same request goes out once without the object, and
	// whether THAT lands is the whole of the evidence.
	if readErr == nil && c.prefsMayBeRefused(model, response.StatusCode, peek) {
		response.Body.Close()
		return c.widenPastTheUncarriedPreference(ctx, request, knobs, stream, began, response.StatusCode, peek)
	}
	if readErr != nil || !c.routingRefusal(model, response.StatusCode, peek) {
		// Not this class. The body is handed back whole — a peek must never
		// shorten what the caller goes on to read.
		response.Body = rewound(peek, response.Body)
		return response, nil
	}
	status := response.StatusCode
	response.Body.Close()
	// THE REFUSAL IS CLASSIFIED ONCE, HERE, AND ACTED ON BEFORE EITHER RECOVERY
	// RUNS. This line is the fork EVERY routing refusal passes through — the
	// walk takes one road out of it and the ladder the other, and both are
	// below here — which is why the two things that are true whatever happens
	// next are true at this line and not on one of the two roads.
	//
	// THE STRIKE IS THE FIRST OF THEM, and it was missing (issue #456). It
	// fired only where a refusal surfaced to a caller as a 4xx
	// ([Client.refuseUpstream]'s call sites); a routing refusal the
	// LADDER absorbed never reached one, so the machine that had just said it
	// cannot serve this model was left standing in the serving set and the next
	// turn chose it again. "This machine refused this model" is true whatever
	// the recovery below does with the request, and it is recorded at the seam
	// where it is known.
	refusal := c.refusalObject(request, knobs, apiError(status, peek))
	c.refuseLane(model, refusal, 0)
	// AND THE SAME MEMO IS TAKEN FOR THE IGNORE LIST, from the only authority on
	// how many machines serve a model. This process holds the lanes it has timed
	// and no denominator, so it cannot tell a veto that narrowed a set of five
	// from one that emptied a set of one — until the router says which it was,
	// in this sentence. It is written here, once, and read on every later encode
	// ([velocityLedger.keepTheSetServable]), so the second request for this
	// model is shaped right rather than paying the same instant refusal again.
	//
	// Only a veto actually carried on this request can teach us about our
	// contribution. Concurrent calls and expiring cooldowns may have changed
	// the shared ledger by the time the refusal returns.
	sent := refusedWirePreferences(response)
	if c.velocity != nil && listEmptied(peek) && sent != nil && len(sent.Ignore) > 0 {
		c.velocity.refuseCoveringIgnore(model)
		// A demand defines its own set and says nothing about other machines.
		if len(sent.Only) == 0 {
			c.velocity.learnUnreachable(model, sent.Ignore)
		}
	}
	// AND A REFUSAL THE ACCOUNT'S OWN SETTINGS CAUSED IS LEARNED EVEN WHEN IT
	// NAMES NO MACHINE (accountset.go). A demanded machine is filed by the strike
	// above; a request with no demand — a ceiling and a ranking — is refused about
	// the set its filters left, and when the router's count of that set and the
	// sheet's agree exactly, those machines are the account's to exclude. Without
	// this, the ceiling that only they fit under was sent again on every turn.
	learnExcludedFromTheSet(model, sent, peek)

	// AND THE SECOND IS A PERSON'S OWN PIN (lanepin.go, issue #456). A pin the
	// router says it cannot serve for this model is stood down for that model,
	// once, and the person is told in a sentence that stays.
	//
	// THE CALL THAT RETIRED IT WIDENS AND TRIES AGAIN RATHER THAN WALKING. One
	// retry, at rung one, which is the rung that takes the whole provider
	// object off — so the request that goes out is exactly the request `auto`
	// would have sent. It is not a re-entry into the ladder: the demand has
	// just been withdrawn, so what was wrong with this request is already
	// fixed, and climbing on to strip the reasoning knob and the tools would be
	// paying for a diagnosis nobody needs. And it is not the walk either: the
	// walk is gated on a purse and on a frontier, and when it declines there is
	// nothing underneath it — which is how the reported turn died with the
	// person's brief unanswered and the router's own sentence on the screen.
	if retirePinnedLane(ctx, model, refusal) {
		return c.widenPastTheRetiredPin(ctx, request, knobs, stream, began, status, peek)
	}
	// THE LANE IS TRIED BEFORE THE REQUEST IS RELAXED. A refusal is a fact
	// about the MACHINE that made it — one endpoint behind a model drops tool
	// calls, another has no room for the output cap, a third has the reasoning
	// knob switched off — and the model's other machines have said nothing.
	// Relaxing here would answer a question nobody asked (tools taken off a
	// request that only needed a different endpoint) while an endpoint that
	// would have taken it whole sat untried. So while the race still has a
	// serving lane that the purse will fund, the refusal is handed back and the
	// walk takes that machine (hedge.go's walk); the ladder runs on the LAST arm
	// the purse will fund — or on the primary when it will fund none — where the
	// evidence really is about the request rather than the endpoint.
	// That is rungs two and three of the ladder in docs/ARCHITECTURE.md, in the
	// order they are written down.
	//
	// AND THE HAND-OFF IS A COMMITMENT, IN ONE CALL. It used to be two: `canWalk`,
	// a PREDICTION that the walk would carry this refusal, and then `deferLadder`,
	// a note saying this door had relied on one. The walk could still decline, and
	// a later arm could die of something that never reaches this door — the
	// measured race's last arm died of a 429 — so the ladder the prediction
	// deferred was skipped and the person got the router's own sentence.
	//
	// [streamWatch.takeRefusal] answers and records together, and what it answers
	// is not "the walk will do it" but "the race OWNS this now": it makes its own
	// moves, and if every arm ends with nobody committed it climbs the ladder it
	// took here (hedge.go's [hedgeRace.exhausted]). A door whose race takes the
	// refusal returns the refusal's own body with the status stripped, so the arm
	// unwinds without a second request; a door whose race declines — a race already
	// won, a ladder already climbed, or no controller at all — climbs it itself.
	watch := streamWatchFrom(ctx)
	if watch.takeRefusal(peek) {
		return &http.Response{
			StatusCode: response.StatusCode,
			Header:     response.Header,
			Body:       rewound(peek, io.NopCloser(strings.NewReader(""))),
		}, nil
	}
	watch.ranLadder()
	return c.recoverFromRefusal(ctx, request, knobs, stream, peek)
}

// sendRepaired encodes the request and sends it, recovering once from the 400s
// this adapter can answer by itself.
//
// They are the same shape of mistake: a request-shape decision made HERE, on a
// field the catalog cannot vouch for. That includes a disable a model refuses,
// a thinking budget or cache marker an endpoint does not accept, and assistant
// reasoning replay an OpenAI-compatible endpoint does not implement. They are
// repaired here because anywhere else they become a failed node the operator
// has to reconfigure around.
//
// The retry costs nothing: a 400 generated no tokens, and the answer is
// remembered so only the first call on a model pays for the discovery.
func (c *Client) sendRepaired(ctx context.Context, request *ai.Request, knobs callKnobs, stream bool) (*http.Response, error) {
	repaired := make(map[string]bool)
	if knobs.trace != nil {
		if knobs.trace.repairs == nil {
			knobs.trace.repairs = repaired
		} else {
			repaired = knobs.trace.repairs
		}
	}
	body, err := c.encodeRequest(request, knobs)
	if err != nil {
		return nil, encodeFailure(err)
	}
	began := logNow()
	response, err := c.send(ctx, request, knobs, body, stream)
	if knobs.quotedPrice != nil {
		return response, err
	}
	// Each repair returns here so the next refusal can name a different field.
	for {
		if err == nil && response.StatusCode == http.StatusPaymentRequired && knobs.affordable == 0 && !repaired["affordable"] {
			peek, readErr := io.ReadAll(io.LimitReader(response.Body, maxErrorPeek))
			if readErr == nil {
				if affordable := affordableTokens(peek); affordable > 0 {
					c.record(recordFacts{ctx: ctx, request: request, knobs: knobs, stream: stream,
						attempt: c.attemptsSoFar(knobs), began: began, status: response.StatusCode,
						err: apiError(response.StatusCode, peek), responseBody: peek})
					knobs.affordable = affordable
					repaired["affordable"] = true
					began = logNow()
					response, err = c.resend(ctx, request, knobs, stream, response)
					continue
				}
			}
			response.Body = rewound(peek, response.Body)
		}
		streamUsage := stream && c.streamUsageSupported(knobs)
		usageRefusalStatus := response != nil && (response.StatusCode == http.StatusBadRequest || response.StatusCode == http.StatusUnprocessableEntity)
		if err != nil || (!endpointRefusalStatus(response.StatusCode) && !(streamUsage && usageRefusalStatus)) {
			return response, err
		}
		model := c.modelFor(request)
		// Two repairs read the body, and they are told apart by what they cost the
		// memo. A learned quirk is a 400 about a knob this adapter chose. Foreign
		// reasoning is a 404 (OpenRouter's spelling) about content the transcript
		// carried from a model the person has since switched away from — it is
		// true of this conversation, not of the model, so it is fixed for this
		// request and remembered nowhere.
		foreign := endpointRefusalStatus(response.StatusCode) && len(knobs.reasoning) > 0
		// The compatible usage option earns only its own repair. Peeking at an
		// unrelated refusal must not admit it to the older learning road.
		repairable := response.StatusCode == http.StatusBadRequest && c.repairable(model, knobs)
		dropEffort := (c.config.DropRefusedEffort || knobs.effort.dropRefused) && c.refusedEffortRepairable(model, knobs, response.StatusCode)
		if !foreign && !repairable && !dropEffort && !(streamUsage && usageRefusalStatus) {
			return response, nil
		}
		peek, readErr := io.ReadAll(io.LimitReader(response.Body, maxErrorPeek))
		switch {
		case readErr != nil:
		case dropEffort && !repaired["refused_effort"] && refusesRequestedEffort(peek):
			c.record(recordFacts{
				ctx: ctx, request: request, knobs: knobs, stream: stream,
				attempt: c.attemptsSoFar(knobs), began: began,
				status: response.StatusCode, err: apiError(response.StatusCode, peek), responseBody: peek,
			})
			c.refusedEffort.Store(normalizeModel(model), true)
			repaired["refused_effort"] = true
			began = logNow()
			response, err = c.resend(ctx, request, knobs, stream, response)
			continue
		case foreign && !repaired["foreign_reasoning"] && refusesForeignReasoning(peek):
			// THE WORDS STILL GO; ONLY THE OTHER MODEL'S THINKING STAYS HOME. A
			// sidecar tagged with its model never gets here (reasoning.go's
			// producedElsewhere); this is the journal written before the tag.
			//
			// The refused shape gets its own row before the repair, because "the
			// call that went out first was refused and the one that came back was a
			// different request" is precisely the fact a log with only the answer
			// on it cannot tell anybody (calllog.go).
			c.record(recordFacts{
				ctx: ctx, request: request, knobs: knobs, stream: stream,
				attempt: c.attemptsSoFar(knobs), began: began,
				status: response.StatusCode, err: apiError(response.StatusCode, peek),
				responseBody: peek,
			})
			knobs.reasoning = nil
			repaired["foreign_reasoning"] = true
			began = logNow()
			response, err = c.resend(ctx, request, knobs, stream, response)
			continue
		case streamUsage && usageRefusalStatus && !repaired["stream_usage"] && refusesStreamUsage(peek):
			c.record(recordFacts{ctx: ctx, request: request, knobs: knobs, stream: stream,
				attempt: c.attemptsSoFar(knobs), began: began, status: response.StatusCode,
				err: apiError(response.StatusCode, peek), responseBody: peek})
			c.streamUsageUnsupported.Store(c.usageEndpoint(knobs), true)
			repaired["stream_usage"] = true
			began = logNow()
			response, err = c.resend(ctx, request, knobs, stream, response)
			continue
		case repairable:
			var learned []string
			for _, repair := range c.learn(model, knobs, peek) {
				if !repaired[repair] {
					repaired[repair] = true
					learned = append(learned, repair)
				}
			}
			if len(learned) > 0 {
				knobs.trace.note(learned...)
				c.record(recordFacts{
					ctx: ctx, request: request, knobs: knobs, stream: stream,
					attempt: c.attemptsSoFar(knobs), began: began,
					status: response.StatusCode, err: apiError(response.StatusCode, peek),
					learned: learned, responseBody: peek,
				})
				began = logNow()
				response, err = c.resend(ctx, request, knobs, stream, response)
				continue
			}
		}
		// Not ours to fix. The body is handed back whole — the caller still has
		// to read the provider's own words to build the error it reports.
		response.Body = rewound(peek, response.Body)
		return response, nil
	}
}

// A task child may repair only an effort it actually sent, on the model's
// precise refusal. Other 400s remain the provider's own error.
func (c *Client) refusedEffortRepairable(model string, knobs callKnobs, status int) bool {
	return status == http.StatusBadRequest && !knobs.relaxed.has(relaxReasoning) && c.resolveEffort(model, knobs.effort) != EffortNone
}

func refusesRequestedEffort(body []byte) bool {
	text := strings.ToLower(string(body))
	return strings.Contains(text, "does not support thinking") || strings.Contains(text, "does not support reasoning")
}

// resend closes a refused answer and sends the request again as the knobs now
// say to shape it. The refusal generated no tokens, so the retry is free.
func (c *Client) resend(ctx context.Context, request *ai.Request, knobs callKnobs, stream bool, refused *http.Response) (*http.Response, error) {
	refused.Body.Close()
	body, err := c.encodeRequest(request, knobs)
	if err != nil {
		return nil, encodeFailure(err)
	}
	return c.send(ctx, request, knobs, body, stream)
}

// repairable reports whether this request carried a knob whose refusal this
// adapter knows how to answer. It is asked before the error body is touched, so
// a 400 that could not be ours costs no extra read.
func (c *Client) repairable(model string, knobs callKnobs) bool {
	return c.resolveEffort(model, knobs.effort) == EffortOff ||
		c.resolveReasoningBudget(model, knobs.effort) > 0 ||
		c.dialectFor(model) == cacheDialectBreakpoints ||
		(len(knobs.reasoning) > 0 && !reasoningReplayRefused(model))
}

// learn reads a refusal for the facts this adapter can remember and names each
// one it learned, so that an empty list is "the next encode will be the same
// request" and a non-empty one is both the decision to resend AND the line the
// model-call log writes about why. Every memo is consulted rather than the
// first match winning, because a single 400 can name more than one field.
func (c *Client) learn(model string, knobs callKnobs, payload []byte) []string {
	var learned []string
	if c.resolveEffort(model, knobs.effort) == EffortOff && refusesDisabledReasoning(payload) {
		noteReasoningMandatory(model)
		learned = append(learned, learnedReasoningMandatory)
	}
	// THE BUDGET IS DROPPED AND THE LEVEL IS KEPT. An endpoint that will not take
	// a thinking allowance still takes the effort word, so the two top rungs of
	// the ladder degrade to the deepest thing this endpoint has a word for
	// instead of falling off it (wire.go's resolveReasoningBudget).
	if c.resolveReasoningBudget(model, knobs.effort) > 0 && refusesReasoningBudget(payload) {
		noteReasoningBudgetRefused(model)
		learned = append(learned, learnedReasoningBudgetRefused)
	}
	if c.dialectFor(model) == cacheDialectBreakpoints && refusesCacheControl(payload) {
		noteCacheControlRefused(model)
		learned = append(learned, learnedCacheControlRefused)
	}
	if len(knobs.reasoning) > 0 && !reasoningReplayRefused(model) && refusesReasoningReplay(payload, knobs.reasoning) {
		noteReasoningReplayRefused(model)
		learned = append(learned, learnedReasoningReplayRefused)
	}
	return learned
}

// attemptsSoFar is which attempt a row about one refused shape belongs to. It
// reads the transport's own count rather than keeping a second one, and answers
// 1 for a call whose knobs carry no trace — a document request, or a test that
// built its knobs by hand.
func (c *Client) attemptsSoFar(knobs callKnobs) int {
	if knobs.trace == nil || knobs.trace.attempts <= 0 {
		return 1
	}
	return knobs.trace.attempts
}

// rewound puts an already-read prefix back in front of a body, so peeking at a
// response cannot shorten what the caller goes on to read. Close still closes
// the underlying body, which is the half that owns a connection.
func rewound(peek []byte, rest io.ReadCloser) io.ReadCloser {
	return struct {
		io.Reader
		io.Closer
	}{Reader: io.MultiReader(bytes.NewReader(peek), rest), Closer: rest}
}

func (c *Client) newRequest(messages []ai.Message, options []ai.Option) (*ai.Request, error) {
	request := &ai.Request{
		Messages: messages,
		Model:    c.config.Model,
	}
	// NO GENERATION PARAMETER IS SET HERE. An absent temperature or output cap
	// is omitted upstream and the provider applies its own default. Explicit
	// caller options below still travel unchanged.
	for _, option := range options {
		if err := option(request); err != nil {
			return nil, fmt.Errorf("apply option: %w", err)
		}
	}
	return request, nil
}

// CompleteWithMessages performs one completion.
//
// ── THE GUARD IS ARMED BY THE CALL, NEVER BY AN AUDIENCE ────────────────────
//
// Every completion is asked for as a STREAM, whether or not anybody attached an
// observer to watch it. The observer decides who is TOLD what arrives; it has
// never had anything to do with whether the call is watched, and until 2026-08
// it silently decided exactly that.
//
// What that cost, measured: a headless `codeaf do` leaf attaches no observer, so
// every one of its calls took the request/response path, whose only bound is
// [adaptiveCompletionTimeout] — a total deadline that caps at fifteen minutes. A
// DeepSeek endpoint accepted a request and never answered; the leaf sat on it
// for 15m24s, a twenty-minute claim reaper then took the node away, and the run
// spent ninety minutes and $0.63 producing nothing. Every detector that would
// have caught it in ninety seconds already existed — streamguard.go's first
// delta bound, its mid-stream gap, its wall derived from the lane's own measured
// history — and every one of them was dormant because a stream nobody was
// reading was not a stream at all.
//
// A fail-safe that arms only when a person is looking is decoration
// . So the shape of the request is decided
// here, by what the adapter needs in order to see, and the observer is optional
// throughout the streamed path.
//
// The accumulated *ai.Response is byte-identical either way, which is what makes
// this a change of transport and not of contract. The one endpoint that cannot
// be served this way says so on the wire — a gateway that takes `stream: true`
// and answers one whole JSON completion — and [Client.unstreamable] remembers it
// from what actually happened, so the fallback is a memo rather than a guess.
func (c *Client) CompleteWithMessages(ctx context.Context, messages []ai.Message, options ...ai.Option) (response *ai.Response, err error) {
	if quote, ok := ctx.Value(quoteBudgetContextKey{}).(*QuoteBudget); ok {
		request, err := c.newRequest(messages, options)
		if err != nil {
			return nil, err
		}
		return c.completeBudgetedRequest(ctx, quote, request)
	}
	// Every failed completion can teach the next encode, including the retry
	// after an empty thinking-only answer.
	defer func() {
		if failure, ok := RefusalFrom(err); ok {
			request, requestErr := c.newRequest(messages, options)
			if requestErr == nil {
				c.rememberContextLimit(c.modelFor(request), failure)
			}
		}
	}()
	ctx = WithPlanOverflowGuard(ctx)
	observer := streamObserverFrom(ctx)
	response, relearned, err := c.completeWithMessagesStreaming(ctx, observer, messages, options...)
	if err != nil {
		return nil, err
	}
	// AN EMPTY ANSWER AT THE CEILING IS A FACT, NOT A RESULT. The 400 path
	// elsewhere learns a model that refuses the disable; this is the other way
	// the same thing shows — the endpoint accepted the disable, thought anyway,
	// and the whole ceiling went to the pass. Learned once, the next encode
	// leaves room (wire.go's thinkingCeiling), so the call is made again with the
	// answer it was always going to need. Once, because a second empty answer
	// WITH the room is a model that has nothing to say, and that is the caller's
	// to hear.
	//
	// The reading is done inside the call so that the row it writes can SAY what
	// the answer taught; the decision to do it twice is made here.
	// A quoted call already spent its only admitted request. Preserve the
	// response and its usage so the caller can settle that paid receipt.
	if relearned && c.config.quotedTokens == 0 && !fixedOutputLimit(ctx) {
		// Bank the superseded answer before another request can fail or be cut.
		// Its usage must not be folded into the final answer's context size.
		noteDiscardedUsage(ctx, response)
		again, _, againErr := c.completeWithMessagesStreaming(ctx, observer, messages, options...)
		return again, againErr
	}
	return response, nil
}

// learnFromAnswer reads one answer for the fact the adapter can act on and
// names it, so an empty list is "the next encode will be the same request" and
// a non-empty one is both the decision to ask again AND the line the
// model-call log writes about why. It stays silent for a model the memo
// already knows — the room was already there, so a blank answer says nothing
// new — and for a call that set no ceiling to spend.
func (c *Client) learnFromAnswer(model string, request *ai.Request, response *ai.Response) []string {
	if request.MaxTokens == nil || c.reasoningUnstoppable(model) {
		return nil
	}
	// THE MEMO IS FOREVER, SO IT IS WRITTEN ONLY ON EVIDENCE. An answer with
	// no usage block cannot be shown to have spent the ceiling, and a reply
	// that was cut while calling a tool has an answer — the call — that
	// merely has no text. Neither says the thinking pass ate the reply, and
	// a fact recorded on a guess would grow every ceiling this model ever
	// gets, on every run, with nothing to unlearn it.
	if response == nil || response.Usage == nil || answeredWithToolCalls(response) {
		return nil
	}
	if !EmptyAtCeiling(response, *request.MaxTokens) {
		return nil
	}
	NoteReasoningDisableIgnored(model)
	return []string{learnedReasoningDisableIgnored}
}

// answeredWithToolCalls reports a reply whose answer is a tool call rather
// than words, which is an answer all the same.
func answeredWithToolCalls(response *ai.Response) bool {
	return response != nil && len(response.Choices) > 0 && len(response.Choices[0].Message.ToolCalls) > 0
}

// completionInOnePiece parses a whole-completion body and folds it into every
// record and measurement one answer feeds.
//
// It is shared by the two paths that can meet one, and it is shared rather than
// copied because the divergence is what this fix is about: the request/response
// path always meets one, and the streamed path meets one when the endpoint
// ignored `stream: true` and answered anyway. Two copies of "read the answer,
// name who served it, rate it, learn from it, write the row" is two places for
// the next fact about an answer to be added to only one of.
//
// stream says which shape the request went out in, so the model-call row says
// what actually happened rather than what the parse looked like.
func (c *Client) completionInOnePiece(
	ctx context.Context,
	request *ai.Request,
	knobs callKnobs,
	payload []byte,
	status int,
	began time.Time,
	logBegan time.Time,
	stream bool,
) (*ai.Response, bool, error) {
	// ONE PARSE. The answer and the router's annotation on it come out of the
	// same decode, because the alternative was reading a megabyte of completion
	// twice to recover one short string from the second pass.
	var decoded servedResponse
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return nil, false, fmt.Errorf("unmarshal response: %w", err)
	}
	response := decoded.Response
	// The usage block was decoded through the shadow so the reasoning count
	// came with it; it goes straight back on the response, where every reader
	// below and above this adapter expects to find it.
	//
	// A whole body carries one usage block and so has nothing to accumulate
	// onto, but it is folded in through the same helper the streamed loop reads
	// its frames with ([usageWire.mergeInto]) rather than assigned here: two
	// readers of one wire shape is how one of them ends up with a law the other
	// has never heard of.
	var reasoningTokens int
	response.Usage, reasoningTokens = decoded.Usage.mergeInto(response.Usage, 0)
	if knobs.trace != nil {
		knobs.trace.usageObservation.observeUsage(decoded.Usage)
		knobs.trace.usageObservation.observeWhole(payload)
	}
	served := servedProvider(decoded.Provider)
	if err := c.terminalResponseError(ctx, request, knobs, &response, served); err != nil {
		c.record(recordFacts{
			ctx: ctx, request: request, knobs: knobs, stream: stream,
			began: logBegan, status: status, served: served, err: err,
			response: &response, reasoningTokens: reasoningTokens, responseBody: payload,
		})
		if knobs.quotedPrice != nil && confirmedQuotedUsage(response.Usage) {
			c.bill(ctx, c.modelFor(request), &response, knobs.trace)
			return &response, false, err
		}
		c.settle(ctx, c.modelFor(request), &response, receiptRefusalReason, len(responseText(&response)), knobs.trace)
		return nil, false, err
	}
	// AND THE SAME SPLIT THE STREAM TAKES, taken over the whole body (answer.go).
	// A gateway that fences its working in `<think>` does it whether or not the
	// request asked for a stream, and an answer that carried the model's private
	// working into the transcript on one transport and not the other would be
	// two accounts of one law.
	c.splitOnePiece(&response)
	// An answer delivered whole has no first token to wait for — the whole thing
	// arrives at once — so it is rated and never judged on TTFT, and it has no
	// mid-stream gaps to judge either. Passing zero says "unmeasured" rather
	// than "instant" (velocity.go).
	// ONE NAME, read off the decode above rather than from a second pass over
	// the payload, and handed to both readers of it: the affinity that keeps a
	// conversation on the endpoint holding its prompt cache, and the rating.
	// A completion teaches the lane its longest reply just as a stream does;
	// without this line a lane that only ever answered whole — every headless
	// worker's — never earned a wall at all.
	// AND THE BASE ITSELF IS READ, ONCE (#433). Whether it named the lane that
	// served this answer is what tells this build whether a routing preference
	// reaches its wire at all — the one reading there is, and prefcarry.go says
	// what it cannot tell apart.
	c.notePrefsFromAnswer(ctx, served)
	if knobs.trace == nil || !knobs.trace.connectionRecovered {
		c.noteRun(c.modelFor(request), served, c.clock().Sub(began))
	}
	noteServed(ctx, served, c.noteEndpointAffinity(ctx, c.modelFor(request), served, response.Usage))
	if knobs.trace == nil || !knobs.trace.connectionRecovered {
		c.noteVelocity(
			c.modelFor(request),
			served,
			0,
			outputTokens(&response, ""),
			c.clock().Sub(began),
			0,
			settledFrom(ctx, response.Usage),
		)
	}
	// Both epilogues or neither: the whole-body path reads the same fourth
	// failure plane the streamed one does, and for the same reason — every
	// headless worker answers whole, and a guard on one transport is a guard a
	// change of default silently removes.
	if cut := c.machineryCut(ctx, request, &response, served, began, tokensIn(responseText(&response))); cut != nil {
		c.record(recordFacts{
			ctx: ctx, request: request, knobs: knobs, stream: stream,
			began: logBegan, status: status, served: served, err: cut,
			responseBody: payload,
		})
		// THROUGH THE ANSWERED DOOR, not the bare one: the provider charged for
		// this 200 whether or not its text was language, and on work that asked
		// for it an answer with no usage block is priced by its receipt
		// ([Client.billAnswered]). The bare door banks nothing without usage, so
		// that charge reached no book at all.
		c.billAnswered(ctx, c.modelFor(request), &response, len(responseText(&response)), knobs.trace)
		if knobs.quotedPrice != nil {
			return &response, false, cut
		}
		return nil, false, cut
	}
	reasonWord, servedWell := answerOutcome(&response)
	// PAST EVERY GUARD, SO THIS LANE SERVED. It is the recovery half of the
	// quality axis and it is what keeps the axis from being a penalty box: a
	// lane demoted for one bad stretch walks back up on the answers it gets
	// right, without waiting for a clock (lanes.go's noteLaneOutcome).
	c.noteLaneOutcome(c.modelFor(request), served, reasonWord, servedWell)
	if servedWell {
		c.noteWorkload(request, knobs, &response, reasoningTokens)
	}
	// What the answer itself taught, read before the row is written so the row
	// can carry it. The caller decides whether to ask again.
	relearned := c.learnFromAnswer(c.modelFor(request), request, &response)
	c.record(recordFacts{
		ctx: ctx, request: request, knobs: knobs, stream: stream,
		began: logBegan, status: status, served: served,
		response: &response, reasoningTokens: reasoningTokens,
		learned: relearned, responseBody: payload,
	})
	// The money, banked at the same instant the log row is written and for the
	// same reason: this is where the fact is known. See billing.go.
	c.billAnswered(ctx, c.modelFor(request), &response, len(responseText(&response)), knobs.trace)
	return &response, len(relearned) > 0, nil
}

// clock is the client's time source, defaulting to the wall clock so a Client
// assembled without one still measures.
func (c *Client) clock() time.Time {
	if c.now == nil {
		return time.Now()
	}
	return c.now()
}

// servedResponse is one completion plus the field the router adds beside it.
//
// The wrapper exists rather than the field being added to ai.Response: the SDK's
// response type is the OpenAI shape, `provider` is the router's own annotation
// on it, and something this adapter reads for its own bookkeeping does not
// belong in a type the whole harness passes around.
type servedResponse struct {
	ai.Response
	// Provider is raw for the reason errorBody's `code` is raw: ONE FIELD OF AN
	// UNEXPECTED TYPE MUST NOT FAIL THE DECODE OF THE WHOLE ANSWER. An endpoint
	// that spelled the name as anything but a string leaves a completion that
	// still parses and a sighting with nobody to attribute, which is what it was
	// when the name was read by a second pass of its own.
	Provider json.RawMessage `json:"provider"`
	// Usage shadows the SDK's own usage block so the one figure its type has no
	// field for is read from THE SAME DECODE as the answer; see [usageWire]. It
	// is folded straight back onto the response below, so nothing downstream
	// sees that it was ever shadowed.
	Usage *usageWire `json:"usage"`
}

// usageWire is the provider's usage block: everything the SDK's own type holds,
// plus the reasoning-token count OpenRouter nests one level down under
// completion_tokens_details and the SDK has no field for.
//
// It shadows rather than re-reads for the reason servedResponse.Provider is
// decoded in one pass: recovering one number by unmarshalling a megabyte of
// completion a second time is the cost this whole shape exists to avoid. The
// embedded value promotes every field the SDK declares, so decoding a usage
// object into this type populates both halves at once.
//
// The reasoning count is the figure that turns "the answer came back empty"
// into "the thinking pass spent the whole ceiling", which is the bug that made
// the model-call log worth building.
type usageWire struct {
	inputReported  bool
	outputReported bool
	totalReported  bool
	ai.Usage
	CompletionTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

// usage is the SDK-shaped half, addressable, and nil when the provider sent no
// usage block at all — which is "unknown" and never "zero".
func (u *usageWire) usage() *ai.Usage {
	if u == nil {
		return nil
	}
	block := u.Usage
	return &block
}

// reasoningTokens is what the thinking pass cost, or zero when the provider did
// not break its output down.
func (u *usageWire) reasoningTokens() int {
	if u == nil {
		return 0
	}
	return u.CompletionTokensDetails.ReasoningTokens
}

// mergeInto folds one usage frame into what the call has counted so far, and
// returns the accumulated block together with the reasoning count that survives
// the frame. It is how a streamed chat and a whole-body one alike fold a usage
// block in, so a second reader cannot drift from the first.
//
// USAGE ACCUMULATES ACROSS THE FRAMES OF ONE CALL: A LATER FRAME NEVER ZEROES A
// COUNT AN EARLIER FRAME CARRIED. Every provider codeaf drives today sends its
// token counts and its price together in one terminal frame, so replacing the
// block wholesale looked right for as long as that held — but that is a property
// of today's endpoints and not of the protocol. An endpoint that reports the
// counts when the answer ends and the price a frame later would have left the
// ledger billing a call whose prompt and completion tokens were both zero, and
// taken the thinking pass's cost down with it.
func (u *usageWire) mergeInto(into *ai.Usage, reasoning int) (*ai.Usage, int) {
	merged := mergeUsage(into, u.usage())
	// The reasoning count rides alongside rather than inside ai.Usage, which has
	// no field for it, and it obeys the same law: a frame that does not break the
	// output down does not erase a breakdown an earlier frame gave.
	if count := u.reasoningTokens(); count != 0 {
		reasoning = count
	}
	return merged, reasoning
}

// mergeUsage folds one usage frame into the block a call has accumulated, under
// the law stated on [usageWire.mergeInto]. It is written over the SDK's own type
// rather than over the wire shadow so that every reader of a streamed usage
// block — chat here, music in music.go — folds by the one rule.
//
// A field is taken from the frame when the frame states it and kept otherwise,
// rather than summed: each frame carries the running TOTALS for the call, so
// adding them would double-count an endpoint that reports twice.
func mergeUsage(into, frame *ai.Usage) *ai.Usage {
	if frame == nil {
		// No usage block on this frame at all, which leaves the call exactly as
		// it was — including a nil block, because a call that never saw a usage
		// frame ends "unknown" and never "zero" (the emptiness law).
		return into
	}
	merged := ai.Usage{}
	if into != nil {
		merged = *into
	}
	takeCount(&merged.PromptTokens, frame.PromptTokens)
	takeCount(&merged.CompletionTokens, frame.CompletionTokens)
	takeCount(&merged.TotalTokens, frame.TotalTokens)
	takeCount(&merged.CacheReadInputTokens, frame.CacheReadInputTokens)
	takeCount(&merged.CacheCreationInputTokens, frame.CacheCreationInputTokens)
	// The OpenAI-style nesting is copied rather than aliased: the frame it came
	// out of is one decode of one event and does not outlive the loop reading it,
	// while the block being built here is handed to the ledger and the journal.
	if nested := frame.PromptTokensDetails; nested != nil && nested.CachedTokens != 0 {
		cached := *nested
		merged.PromptTokensDetails = &cached
	}
	// Cost is a pointer because nil means "unknown" rather than "free", so what
	// counts as stated here is a pointer that is set. A frame is still allowed to
	// say a call was free — but only when nothing before it reported a real
	// price, which is the same law the counts follow.
	if frame.Cost != nil && (*frame.Cost != 0 || merged.Cost == nil) {
		cost := *frame.Cost
		merged.Cost = &cost
	}
	return &merged
}

// takeCount folds one count of a usage frame into the call's own, under the law
// stated on [usageWire.mergeInto]: a frame that states the figure wins, and a
// frame that is silent about it leaves what was already there.
func takeCount(into *int, frame int) {
	if frame != 0 {
		*into = frame
	}
}

// servedProvider reads the endpoint the router says answered. An absent field is
// not an error — every non-router endpoint sends none — it is simply nobody to
// attribute the measurement to.
func servedProvider(raw json.RawMessage) string {
	var served string
	if err := json.Unmarshal(raw, &served); err != nil {
		return ""
	}
	return strings.TrimSpace(served)
}

// outputTokens is what an answer was worth, by the provider's own count when it
// sent one and by the four-bytes-a-token approximation when it did not.
//
// The approximation is deliberately crude and only ever feeds the rate: it
// decides whether an endpoint is above or below a threshold three times lower
// than any healthy endpoint's real rate, and it is never billed, never shown as
// a token count, and never folded into usage.
func outputTokens(response *ai.Response, text string) int {
	if response != nil && response.Usage != nil && response.Usage.CompletionTokens > 0 {
		return response.Usage.CompletionTokens
	}
	if text == "" && response != nil {
		for _, choice := range response.Choices {
			for _, part := range choice.Message.Content {
				text += part.Text
			}
		}
	}
	return tokensIn(text)
}

// stampCut writes onto a cut the three facts only the read loop holds: who the
// stream said was serving it, how long it had been open, and how much the model
// had written. See [StreamCut.Provider] for who reads them.
//
// The token figure is the estimate, because a cut stream never delivered a usage
// block — the provider counts at the end and there was no end. It is the same
// estimator a finished stream falls back to (outputTokens), so a row that says
// "eleven hundred tokens in eighteen minutes" is comparable with the call rows
// beside it — and on a guarded stream it is the stream wall's own count
// ([stallWatch.tokens]), so the row and the decision it records are one figure.
func (c *Client) stampCut(ctx context.Context, cut *StreamCut, served string, began time.Time, tokens int) {
	if cut == nil {
		return
	}
	cut.Provider = strings.TrimSpace(served)
	cut.Ran = c.clock().Sub(began)
	cut.Tokens = tokens
	// AND WHETHER THERE WAS ANYWHERE ELSE TO GO, which is this layer's fact and
	// nobody else's. The layer that decides how many times to ask again cannot
	// see it ([StreamCut.OneMachine], [Client.cutHadOneMachine]).
	cut.OneMachine = c.cutHadOneMachine(ctx, cut.Provider)
}

// cutHadOneMachine says whether a cut request had NO POOL AT ALL behind it, so
// that the next ask can only land on the same machine.
//
// A REQUEST THAT EXPRESSED NO PREFERENCE IS NOT THAT (#1343). This read
// `served == "" && askedFor(ctx) == ""` until 2026-09-23, and [askedFor] is
// empty whenever no lane choice was drawn — which is the shipped router under
// its default `routing simple` with no pin, under `routing off`, under a talk
// lane that names the router itself, and under `auto` while the gate holds the
// model. Every one of those is a POOL: the router answers the next ask from
// whichever of the model's machines it likes. So an ordinary pool user whose
// stream died before naming its server was told they were on one machine, and
// once no model was left to move to, that was the wait with no end.
//
// ONE MACHINE IS NOW POSITIVE EVIDENCE OF ONE, and there are exactly three:
//
//   - A PIN TO ONE LANE. A person named one machine by hand and nothing may
//     route around it, so the next ask lands there whatever else is behind the
//     model ([lanes.Choice.Pinned]).
//   - A CONNECTED DIRECT SERVICE, which has one road ([Config.Direct]).
//   - A BASE WITH NO ROUTER BEHIND IT — a person's own base url, a local
//     server — that named no machine and was asked for none. A base is a router
//     when it is the shipped one ([LaneSheetCertain]) or has handed back an
//     endpoints page ([Client.baseServesLanes]); either is a pool whatever the
//     routing row says, because the row steers the router and does not remove it.
//
// ANY DOUBT READS AS A POOL. The pool's answer is the short allowance a cut had
// before #1343; the one machine's answer is a wait that may not end. The first
// is wrong by a turn given up a little early, the second by a person waiting on
// a pool that will never be declared down.
func (c *Client) cutHadOneMachine(ctx context.Context, served string) bool {
	if choice, made := laneChoiceFromContext(ctx); made && choice.Pinned && len(choice.Only) == 1 {
		return true
	}
	if strings.TrimSpace(served) != "" {
		return false
	}
	if c.config.Direct {
		return true
	}
	if LaneSheetCertain(c.config.BaseURL) || c.baseServesLanes() {
		return false
	}
	return strings.TrimSpace(askedFor(ctx)) == ""
}

// machineryCut reads a COMPLETE answer for the fourth failure plane — the
// reply that is the model's own tool grammar written as text ([MachineryLeak])
// — and returns the cut to fail the call with, or nil for a clean answer.
//
// It runs at the epilogue rather than inside the read loop because the shape
// can only be judged whole: a healthy tool-calling reply and a leak can share
// their first five hundred bytes. And it does everything the mid-stream cuts
// do, for the same reasons written at their site: the lane is struck so the
// ladder's next ask lands somewhere else, and the endpoint pin is released
// because an endpoint serving unparsed grammar is failing this lineage.
func (c *Client) machineryCut(ctx context.Context, request *ai.Request, response *ai.Response, served string, began time.Time, tokens int) *StreamCut {
	// It answers to the same switch the degeneration guard does, because it is
	// the same kind of judgment — a reading of the reply's shape — and `reply
	// guard off` promises the person sees whatever arrives.
	if !babbleGuardOn(ctx) || !MachineryLeak(request, response) {
		return nil
	}
	cut := &StreamCut{Reason: CutMachinery}
	c.stampCut(ctx, cut, served, began, tokens)
	cut.Rerouted = c.noteCutProvider(ctx, c.modelFor(request), served)
	// AND THE BELIEF LEARNS THAT THIS LANE SERVED SOMETHING UNUSABLE, which is
	// the claim the strike above cannot make: a strike expires in five minutes
	// and says only "not now", while an endpoint serving its model's unparsed
	// chat template is one whose ANSWERS are wrong, and that is the quality
	// axis (lanes.go's noteLaneOutcome).
	c.noteLaneOutcome(c.modelFor(request), served, cut.Reason.word(), false)
	c.releaseEndpoint(ctx, c.modelFor(request))
	return cut
}

// rescuedStreamCut reads a COMPLETE rescue for the F20 failure plane — a
// stream that closed after a hedge or walk and is not language — and
// returns the cut to fail the arm with, or nil for a clean answer.
//
// It answers only on a rescue (`hedgeLane` is set). The primary of a
// hedged race is judged in [hedgeRace.refuseCorrupt], because that is
// the moment the race would otherwise name a winner.
func (c *Client) rescuedStreamCut(ctx context.Context, request *ai.Request, response *ai.Response, served string, began time.Time, tokens int) *StreamCut {
	if hedgeLaneFrom(ctx) == "" {
		return nil
	}
	err := rescuedStreamError(response)
	if err == nil {
		return nil
	}
	cut, ok := CutFrom(err)
	if !ok {
		cut = &StreamCut{Reason: CutBabble}
	}
	c.stampCut(ctx, cut, served, began, tokens)
	cut.Rerouted = c.noteCutProvider(ctx, c.modelFor(request), served)
	c.noteLaneOutcome(c.modelFor(request), served, cut.Reason.word(), false)
	c.releaseEndpoint(ctx, c.modelFor(request))
	return cut
}

// completeWithMessagesStreaming performs one completion over a GUARDED stream:
// the silence bounds, the wall and the degeneration guard in streamguard.go all
// ride on it. The accumulated response is the same shape callers already parse
// after the stream closes.
//
// The observer may be nil, and on every headless run it is. Whether a person is
// watching decides who is TOLD what arrives and nothing else — see the law on
// [Client.CompleteWithMessages] — so it is filled in with a no-op here rather
// than guarded at forty call sites inside the read loop.
//
// The second return value is the relearn flag [Client.learnFromAnswer] produces:
// this answer taught the adapter that the model ignores the reasoning disable,
// so the caller should ask once more with the room left for it.
func (c *Client) completeWithMessagesStreaming(
	ctx context.Context,
	observer StreamObserver,
	messages []ai.Message,
	options ...ai.Option,
) (*ai.Response, bool, error) {
	if observer == nil {
		observer = func(StreamEvent) {}
	}
	relearned := false
	request, err := c.newRequest(messages, append(append([]ai.Option(nil), options...), ai.WithStream()))
	if err != nil {
		return nil, false, err
	}
	request.Stream = true
	// THE LANE CHOICE IS MADE ONCE, HERE, AND EVERYTHING DOWNSTREAM READS IT.
	//
	// It is a sampled decision (`internal/lane`'s Thompson draw), so asking for
	// it twice gives two different answers — and this call would have asked
	// twice: once for the watch that decides whether to hedge and where to, and
	// once inside the encoder for the `provider.order` that actually goes on the
	// wire. A watch waiting on a lane the wire never asked for is a hedge fired
	// at the wrong moment toward the wrong alternative, and nothing in either
	// half would look wrong on its own. Made here, the two are the same choice
	// by construction — and so is every rung of the endpoint ladder and every
	// retry, which each re-encode the same request.
	ctx = c.withLaneChoice(ctx, request)
	// AND THE QUESTION'S OWN REPORT IS OPENED HERE, ONCE, FOR WHOEVER ASKED TO
	// WATCH IT RUN (callprogress.go). It is opened here for the reason the phase
	// clock below it is: a raced request is still ONE question, and an arm
	// re-entering this function on a child context finds the one already open
	// rather than starting a second account of the same work. The call that
	// opened it is the call the question returns through, so it is the only one
	// that may say the question is over.
	ctx, questionProgress := beginCallProgress(ctx, c.modelFor(request))
	if questionProgress != nil {
		defer questionProgress.finished()
	}
	// AND THE PHASE CLOCK, ONCE, FOR THE WHOLE REQUEST (phase.go). It is
	// created here rather than below the race because a raced request is still
	// ONE request: two arms making two clocks would have the surface told
	// "writing" by the arm nobody is hearing while the other was still waiting
	// for its first word. An arm inherits the clock from the context and the
	// outermost call is the only one that ends it.
	phase := phaseClockFrom(ctx)
	if phase == nil {
		phase = c.newPhaseClock(ctx, c.modelFor(request))
		ctx = withPhaseClock(ctx, phase)
		defer phase.done()
	}
	phase.useDoor(c.config.BillingDoor)
	// ONLY THE ARM THE PERSON IS HEARING NARRATES. An arm of a race runs this
	// same function on a child context and inherits the same clock; if it told
	// its own story the surface would be shown "connecting" by the rescue while
	// the answer it is drawing was already being written (hedge.go's one-voice
	// rule, said here about the clock instead of about the deltas).
	if streamWatchFrom(ctx).speaking() {
		phase.enter(PhaseConnecting, "")
	}
	// THE CONTROLLER, ON EVERY CALL, AND THE ONE PLACE IT IS BUILT (hedge.go).
	//
	// Every token-generating call that goes through this function is watched by
	// one controller — with or without a routing choice, with or without an
	// alternative, whatever the role. The race with one arm is still a race: it
	// observes, it reports, and it can act; what a cold ledger costs is an act
	// of [control.Report] rather than one of [control.Hedge], and never the
	// absence of a clock. The old gate asked the router for an opinion first,
	// so the case that most needed a deadline — a model nobody has measured —
	// was the one case that got none, and a turn waited three minutes.
	//
	// A build with no controller installed falls straight through to the loop
	// below, byte for byte as it was: that is the legal empty state
	// `internal/lane`'s seam documents, and each arm of a race reaches this
	// same line on a child context and passes it for the same reason.
	if race, watched := c.raceFor(ctx, observer, lanes.Controller(), c.modelFor(request)); watched {
		return race.run(ctx, messages, options...)
	}
	began := c.clock()
	// The log's own start, on the world's clock rather than the measurement
	// seam (calllog.go's logNow).
	logBegan := logNow()
	// THE GUARD'S OWN CANCEL, above send's. A stream that has to be cut — the
	// endpoint gone quiet, the reply gone to soup — is cut by cancelling the
	// request, because the reader is parked inside Read on a socket and only the
	// transport can unblock it (the same reasoning transport.go's idle watchdog
	// gives). It is deferred so every path releases the request goroutine,
	// including the ordinary clean end.
	//
	// A STREAM THAT RECONCILES RECEIPTS WAITS BRIEFLY FOR ITS GENERATION ID
	// BEFORE IT TAKES THE CALLER'S CANCEL. The first SSE frame is what names the
	// generation, and a provider that has accepted the request has already begun
	// billing it; cutting the socket before that frame lands throws the id away
	// and leaves [Client.settle] nothing to ask a receipt for, so the charge is
	// in no book at all (#2566). So the guard no longer inherits the caller's
	// cancel outright: a call nobody reconciles — or a direct service, which has
	// no receipt route to ask — is still cut the instant the caller lets go, and
	// one that does reconcile is cut when its first frame names the id or after
	// [receiptStreamIDWait] on a silent wire, whichever comes first. A deadline
	// expiring is a cancel like any other and gets the same hold.
	//
	// THE CUT CARRIES THE CALLER'S OWN CAUSE. The transport reports a cancelled
	// request as its context's cause, and that cause is the door that ended the
	// call — the person's stop, a call wall's ran-out-of-time — which every row
	// and every error above this one reads. A guard cut on the caller's behalf
	// therefore cancels with [context.Cause] of the caller, exactly what the
	// child context this used to be inherited; the stall watch's own cuts stay
	// plain cancellations, as they were.
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	guardCtx, cutStreamCause := context.WithCancelCause(context.WithoutCancel(ctx))
	cutStream := func() { cutStreamCause(nil) }
	defer cutStream()
	cutForCaller := func() { cutStreamCause(context.Cause(ctx)) }
	var haveStreamID atomic.Bool
	var holdTimer atomic.Pointer[time.Timer]
	defer func() {
		if timer := holdTimer.Load(); timer != nil {
			timer.Stop()
		}
	}()
	stopCallerCancel := context.AfterFunc(ctx, func() {
		if c.config.Direct || reconcileFrom(ctx) == nil || haveStreamID.Load() {
			cutForCaller()
			return
		}
		holdTimer.Store(time.AfterFunc(receiptStreamIDWait, cutForCaller))
		// The id may have landed between the check above and the timer being
		// armed; the decode loop only cuts once it can see the caller has gone,
		// so the second look here is what keeps that interleaving from waiting
		// out the whole hold.
		if haveStreamID.Load() {
			cutForCaller()
		}
	})
	defer stopCallerCancel()
	// Resolved once and held, because every row this stream writes is built
	// from them and the trace inside them is what counts its attempts
	// (calllog.go).
	knobs := knobsFrom(ctx)
	// AND WHATEVER THIS CALL LEAVES OPEN IS CLOSED ON THE WAY OUT. Every path
	// below writes the row for the attempt it ended, and five comments in this
	// package say so — and 527 attempts over ten days still left a start row
	// with nothing under it, because an exit nobody had thought of returned past
	// all of them. The law is kept here instead of by every path remembering it
	// (calllog.go's [callTrace.open]). It does nothing on an ordinary call.
	defer func() {
		c.closeOpenAttempt(ctx, knobs.trace, endedBy(ctx))
		knobs.trace.finishAttempt()
	}()
	// The lane watch this stream reports to, nil on every call that is not an
	// arm of a race (hedge.go). Every use of it below is a nil-safe method
	// call, so an unwatched stream pays one nil check per delta.
	watch := streamWatchFrom(ctx)
	httpResponse, err := c.sendShaped(guardCtx, request, knobs, true)
	if err != nil {
		return nil, false, err
	}
	defer httpResponse.Body.Close()
	if httpResponse.StatusCode >= 400 {
		payload, _ := io.ReadAll(io.LimitReader(httpResponse.Body, maxErrorPeek))
		refusal := apiError(httpResponse.StatusCode, payload)
		comeback := retryAfter(httpResponse)
		c.record(recordFacts{
			ctx: ctx, request: request, knobs: knobs, stream: true,
			began: logBegan, status: httpResponse.StatusCode,
			err: refusal, responseBody: payload, retryAfter: comeback,
		})
		c.refuseUpstream(request, knobs, refusal, "", comeback)
		return nil, false, refusal
	}
	// AN ENDPOINT THAT ANSWERED IN ONE PIECE IS NOT A STREAM, AND SAYS SO IN ITS
	// CONTENT TYPE. A gateway behind CODEAF_BASE_URL may take `stream: true` and
	// serve a whole completion anyway; feeding that body to the SSE decoder finds
	// no `data:` frames and would hand the caller an empty answer for a call it
	// paid for.
	//
	// THE ANSWER IS KEPT. It is a real completion, already generated and already
	// billed, and asking again to get it in a shape we prefer would pay for it
	// twice. So it is parsed here through the same door the request/response path
	// uses, and the ENDPOINT is remembered instead: from the next call on, this
	// client stops asking a gateway for a dialect it has demonstrated it does not
	// speak, and stops paying the streaming transport's header deadline to find
	// that out again.
	if !isEventStream(httpResponse.Header.Get("Content-Type")) {
		c.unstreamable.Store(true)
		payload, readErr := io.ReadAll(io.LimitReader(httpResponse.Body, maxResponseBytes))
		if readErr != nil {
			// A body that breaks off after the headers is an attempt that
			// failed, and it leaves its end row like any other; without one the
			// log shows the call in flight forever.
			readErr = fmt.Errorf("read response: %w", readErr)
			c.record(recordFacts{
				ctx: ctx, request: request, knobs: knobs, stream: true,
				began: logBegan, status: httpResponse.StatusCode, err: readErr,
			})
			return nil, false, readErr
		}
		return c.completionInOnePiece(ctx, request, knobs, payload, httpResponse.StatusCode, began, logBegan, true)
	}
	// The silence watchdog starts the moment the headers land, which is the
	// moment the endpoint has accepted the request and owes an answer
	// (streamguard.go). Only the MODEL WRITING moves its clock; keepalives buy
	// bounded patience instead — the decoder reports them through the alive
	// seam below, and streamguard.go says exactly what they are worth.
	//
	// AND THE WALL STARTS WITH IT (streamguard.go's THE WALL). It opens at the
	// lineage's widest — no chunk has named a serving endpoint yet — and
	// narrows to the lane's own the moment one does, below. The pace it is
	// judged at when it fires travels with it, by the same rule.
	stall := newPatientStallWatch(ctx, cutStream, c.streamWall(c.modelFor(request), ""), c.streamPace(c.modelFor(request), ""), c.patience())
	defer stall.stop()
	// THE MOMENT THE ENDPOINT OWES AN ANSWER is the moment this arm's wait
	// really began, and it is taken from the reading above rather than from a
	// clock read of this seam's own: the controller runs on the world's clock
	// (hedge.go's waitNow) and a measurement seam a test has scripted must not
	// be spent on bookkeeping.
	watch.opened(waitNow())
	// THE ENDPOINT HAS ACCEPTED THE REQUEST AND OWES AN ANSWER, which is a
	// different wait from the handshake before it and the only one a hedge
	// deadline belongs to. The consequence rides with it when there really is
	// one — a lane to go to and a moment to go at — and is absent otherwise,
	// because a countdown that expires and does nothing is the surface lying
	// about the machinery (phase.go).
	if watch.speaking() {
		deadline, alt := watch.consequence()
		if alt == "" || deadline.IsZero() {
			phase.firstWord(time.Time{}, "")
		} else {
			phase.firstWord(deadline, strings.ToLower(alt))
		}
	}
	// And the degeneration guard, unless this call has it switched off. It is
	// nil rather than dormant when off, so a call that is not watching pays
	// nothing per delta for the fact.
	//
	// There are TWO of it, one per channel. `babble` reads the answer, which
	// is what the person is watching; `thoughts` reads the WORKING — the
	// reasoning channel, and working that arrived fenced inside `content`
	// (answer.go) — because the commonest shape of this failure on the open
	// models lives there: a serving stack that loops one token inside the
	// thinking pass (sgl-project/sglang#36669 is the reproduced case) shows a
	// person nothing at all while it runs to the output ceiling and bills
	// every token of it. A loop nobody can see is still a loop.
	var babble, thoughts *babbleWatch
	if babbleGuardOn(ctx) {
		babble, thoughts = &babbleWatch{}, &babbleWatch{}
	}
	// THE ONLY PLACE TTFT IS REALLY OBSERVABLE. The two facts the ledger wants
	// are separated by the stream itself: how long the endpoint took to say
	// anything, and how fast it wrote once it had started. Timing them together
	// would price a warm endpoint behind a long prompt as a slow one.
	var served string
	var firstToken time.Time
	var visibleProgress progressTokens
	// What the thinking pass cost, off the same terminal usage frame the token
	// counts come from. Zero until one arrives, which is "the provider did not
	// break its output down" and never "it did not think".
	reasoningTokens := 0
	// The working itself, kept ONLY while somebody is recording this run
	// (internal/trace). A streamed answer is assembled from its frames and the
	// thinking is never part of the assembled reply, so this is the one moment
	// the record can see it at all — and holding a model's whole deliberation
	// in memory on every ordinary run, for nobody, is exactly the cost the
	// switch exists to avoid.
	var thoughtRecord *strings.Builder
	if !transientMessages(ctx) && trace.For(ctx) != nil {
		thoughtRecord = &strings.Builder{}
	}

	// Read once per call rather than once per event: the session does not
	// change mid-stream, and this loop already runs against the connection's
	// idle watchdog (see the note below on why the observer stays trivial).
	session := streamSessionFrom(ctx)
	observer(StreamEvent{Kind: StreamStarted, Session: session})
	finished := false
	defer func() {
		if !finished {
			observer(StreamEvent{Kind: StreamFailed, Session: session})
		}
	}()

	response := &ai.Response{Model: request.Model}
	var content strings.Builder
	var tools toolCallAccumulator
	// THE ONE DECISION ABOUT WHAT IS ANSWER AND WHAT IS WORKING, taken here so
	// that the observer the surface draws from and the `content` that becomes
	// the assistant message are two spendings of ONE reading (answer.go). It is
	// per response and not per client: the state it holds is about the reply
	// being read now.
	var split answerSplit
	finishReason := ""
	thinking := false
	// thoughtBegan is when this run of reasoning started, and it is held so that
	// how long the whole phase lasted can be FOLDED BACK when the first word of
	// answer ends it.
	//
	// A DURATION MODEL THAT IS NEVER MEASURED IS A PRIOR FOREVER. The controller
	// judges a run of thought against how long this model's thinking usually
	// lasts, and that belief is only worth having if the finished ones teach it:
	// without this, a model that deliberates for a minute by design and one that
	// has hung look alike for as long as the prior is wide.
	var thoughtBegan time.Time
	// The rung it was asked at, resolved once: how long a model deliberates is a
	// property of the model AND of the effort it was told to spend.
	effortRung := c.recordedEffort(c.modelFor(request), knobsFrom(ctx))
	// The decoder is ours rather than the SDK's, and sse.go says why: the SDK's
	// accumulation is quadratic in the length of a single message, which costs
	// about a gigabyte of copying to deliver one four-megabyte reasoning block.
	// It decodes the same framing to the same chunks — that equivalence is the
	// whole of its test — so the only difference here is the copying.
	//
	// The loop below is deliberately trivial: the observer is called
	// synchronously and in order, so it must not work. The one live observer
	// (chat's head stream) does nothing but translate the event and hand it to
	// a buffered channel with a ctx escape, which is the contract to keep —
	// anything heavier would be paid per token, in the read loop, against the
	// connection's idle watchdog.
	decoder := newSSEDecoder(httpResponse.Body)
	decoder.alive = stall.alive
	if watch != nil {
		// A ROUTER'S COMMENT LINE IS PROOF ABOUT THE PATH. It buys the stall
		// guard bounded patience (streamguard.go) and it tells the lane watch
		// that the connection is alive but the model has not started — which is
		// exactly the difference between a slow lane and a dead path.
		decoder.alive = func() {
			stall.alive()
			// A BEAT IS PROOF ABOUT THE PATH AND ABOUT NOTHING ELSE. It never
			// resets the silence clock: a clock it reset would be a clock a
			// router could hold open forever by saying nothing in a well-formed
			// way. It is reported AS a beat, in the same reading the words and
			// the thoughts arrive in, so the controller can tell a dead path
			// from a slow lane without a second door.
			watch.note(control.Reading{At: waitNow(), Beat: true})
		}
	}
	// lastWrite and widestGap watch the same deltas the stall guard does, for
	// the ledger rather than for a cut: an endpoint that finished its answer
	// but delivered it in lumps is working, slowly, and "working slowly" is
	// the lag law's department (velocity.go's LagGap).
	var lastWrite time.Time
	var widestGap time.Duration
	// soup is the one road out for a reply that stopped being language,
	// whichever channel it stopped on. The lane is struck, the quality belief
	// learns the plainest thing it can, the pin moves, and nothing past this
	// point becomes a response — so no soup is ever returned to the turn loop
	// and none of it reaches the transcript.
	soup := func() (*ai.Response, bool, error) {
		cut := &StreamCut{Reason: CutBabble}
		c.stampCut(ctx, cut, served, began, stall.tokens())
		cut.Rerouted = c.noteCutProvider(ctx, c.modelFor(request), served)
		// Soup is the plainest possible statement that this lane's answers
		// cannot be used, so it is the plainest thing the quality belief can
		// learn (lanes.go's noteLaneOutcome).
		c.noteLaneOutcome(c.modelFor(request), served, cut.Reason.word(), false)
		// An endpoint producing soup has failed this lineage as surely as one
		// that went quiet, so the pin moves too.
		c.releaseEndpoint(ctx, c.modelFor(request))
		c.settle(ctx, c.modelFor(request), response, cut.Reason.word(), content.Len(), knobs.trace)
		return nil, false, cut
	}
	for {
		chunk, decodeErr := decoder.DecodeChunk()
		if decodeErr != nil {
			if errors.Is(decodeErr, io.EOF) {
				break
			}
			// A WATCHDOG'S CUT IS NOT A TORN CONNECTION, and it outranks the
			// decode error it caused: cancelling the request is how the cut is
			// made, so the read always fails afterwards and the failure it
			// reports is a symptom. The person's own interrupt is checked
			// against the CALLER'S context and never against this one, so a
			// stop that lands while a watchdog is firing still reads as a stop.
			if cut := stall.cut(); cut != nil && ctx.Err() == nil {
				// HOW FAR IT GOT, ON THE CUT ITSELF. A journal row about a cut
				// that cannot say who was serving or how much answer had
				// arrived is the row that made this whole bound guesswork the
				// first time ([StreamCut.Provider]).
				c.stampCut(ctx, cut, served, began, stall.tokens())
				// Whether the ledger took the lane away travels ON the cut: the
				// turn loop decides how many more times to ask this model from
				// it, and it has no other way to know ([StreamCut.Rerouted]).
				cut.Rerouted = c.noteCutProvider(ctx, c.modelFor(request), served)
				// AND THE BELIEF LEARNS IT TOO. A stream this process gave up on
				// produced no usable answer, whichever bound decided, and that is
				// a claim about the lane's ANSWERS rather than about its speed —
				// so it decays the quality belief and recovers by service, rather
				// than expiring on a five-minute clock (lanes.go).
				c.noteLaneOutcome(c.modelFor(request), served, cut.Reason.word(), false)
				// A stream that went quiet is an endpoint failing this lineage,
				// which is the one thing that moves a pin (affinity.go).
				c.releaseEndpoint(ctx, c.modelFor(request))
				// AND IT IS HOW THE CALL ENDED, so it ends the call's row too.
				// A cut is the single outcome a log most needs to carry: the
				// endpoint accepted the request, answered 200, and then said
				// nothing for long enough to be given up on.
				c.record(recordFacts{
					ctx: ctx, request: request, knobs: knobs, stream: true,
					began: logBegan, status: httpResponse.StatusCode, served: served, err: cut,
					// A CUT STREAM WAS PAID FOR (calllog.go's pricing block).
					// Whatever this process could not use, the provider counted
					// and billed, and the row that says how much is the only
					// place the money and the failure appear together.
					response: response, reasoningTokens: reasoningTokens,
					ttft: firstTokenAfter(began, firstToken),
				})
				c.settle(ctx, c.modelFor(request), response, cut.Reason.word(), content.Len(), knobs.trace)
				return nil, false, cut
			}
			// A stream that broke off for any reason but a cut — the caller
			// gave up on it, or the connection went — still ends its row;
			// without one the log shows the call in flight forever.
			decodeErr = fmt.Errorf("decode stream: %w", decodeErr)
			c.record(recordFacts{
				ctx: ctx, request: request, knobs: knobs, stream: true,
				began: logBegan, status: httpResponse.StatusCode, served: served, err: decodeErr,
				response: response, reasoningTokens: reasoningTokens,
				ttft: firstTokenAfter(began, firstToken),
			})
			c.settle(ctx, c.modelFor(request), response, receiptTornReason, content.Len(), knobs.trace)
			return nil, false, decodeErr
		}
		if response.ID == "" {
			response.ID = chunk.ID
			response.Object = chunk.Object
			response.Created = chunk.Created
			// THE ID IS WHAT THE HOLD WAS WAITING FOR. Once it is known the
			// receipt can be asked for whatever happens next, so a caller who
			// has already let go is let go of now rather than at the end of
			// [receiptStreamIDWait].
			if response.ID != "" {
				haveStreamID.Store(true)
				if ctx.Err() != nil {
					cutForCaller()
				}
			}
		}
		if chunk.Model != "" {
			if response.Model != chunk.Model {
				reportServedModel(ctx, chunk.Model)
			}
			response.Model = chunk.Model
		}
		if chunk.Provider != "" {
			watch.serve(chunk.Provider)
			if watch.speaking() {
				phase.serve(chunk.Provider)
			}
			if served == "" {
				// The first naming is what narrows the wall onto the lane that
				// is actually serving; [stallWatch.rewall] does it once and
				// measures the new bound from when the stream opened.
				stall.rewall(c.streamWall(c.modelFor(request), chunk.Provider), c.streamPace(c.modelFor(request), chunk.Provider))
				// And it narrows the SILENCE bound the same way, onto what this
				// lane's measured rate says a gap between two tokens should be
				// ([stallWatch.regap]). The two travel together because they
				// answer the same question about the same lane at the same
				// moment: one about how long a reply may go on, one about how
				// long it may stop.
				stall.regap(c.streamGap(c.modelFor(request), chunk.Provider))
			}
			served = chunk.Provider
		}
		// A REFUSAL DELIVERED INSIDE A 200 IS STILL A REFUSAL. The router accepted
		// the request, sent its headers, and then said the upstream broke; every
		// other layer here would read the stream that follows as a short answer.
		// It ends the call as an error, releases the pin and takes the lane away,
		// exactly as the same refusal arriving before the headers would (sse.go
		// says what it cost when this field was not read at all).
		if refusal := streamRefusal(chunk.Error); refusal != nil {
			// THE DOOR IS ASKED BEFORE THE ROW IS WRITTEN, because it is the
			// door that folds the name of the machine this stream was being
			// served by onto a refusal that carried none (velocity.go's
			// [Client.refuseUpstream] → [nameServed]) — and that name is what
			// the ledger, every later reader of [RefusalFrom], and this row
			// need. A 429 in here is paced against that machine exactly as the
			// same 429 arriving as a status would be; the two paths share one
			// function so they cannot drift apart again.
			c.refuseUpstream(request, knobs, refusal, served, 0)
			c.record(recordFacts{
				ctx: ctx, request: request, knobs: knobs, stream: true,
				began: logBegan, status: httpResponse.StatusCode, served: served, err: refusal,
				response: response, reasoningTokens: reasoningTokens,
				ttft: firstTokenAfter(began, firstToken),
			})
			c.releaseEndpoint(ctx, c.modelFor(request))
			c.settle(ctx, c.modelFor(request), response, receiptRefusalReason, content.Len(), knobs.trace)
			return nil, false, refusal
		}
		if chunk.Usage != nil {
			// FOLDED IN, NEVER SWAPPED IN: a frame carrying only the price does
			// not zero the counts the frame before it carried (see
			// [usageWire.mergeInto], which both transports read a usage frame
			// through).
			response.Usage, reasoningTokens = chunk.Usage.mergeInto(response.Usage, reasoningTokens)
			if knobs.trace != nil {
				knobs.trace.usageObservation.observeUsage(chunk.Usage)
			}
		}
		for _, choice := range chunk.Choices {
			if choice.Index != 0 {
				continue
			}
			if knobs.trace != nil {
				knobs.trace.usageObservation.observeDelta(choice.Delta)
			}
			// THE SPLIT IS TAKEN FIRST AND ONCE (answer.go), because every line
			// below wants its answer rather than the channel the bytes came in
			// on: what the person is shown, what the response accumulates, what
			// the babble guard reads, and what the phase clock calls this moment.
			answerText, workingText := split.content(choice.Delta.Content)
			// AND A TOOL CALL'S ARGUMENTS ARE ANSWER TOO, which is the other half
			// of the same reading and the one the split cannot make: they arrive
			// on their own field. See the reading below for why.
			callText := choice.Delta.callText()
			// Reasoning counts as the first token. It is the endpoint writing —
			// billed, streamed, and the thing the person is waiting through —
			// and a reasoning model that thinks for a minute before its first
			// word of answer is not an endpoint that took a minute to respond.
			if firstToken.IsZero() && (choice.Delta.Content != "" || choice.Delta.thinking() || len(choice.Delta.ToolCalls) > 0) {
				firstToken = c.clock()
				replyStarted(ctx)
			}
			// THE MODEL WRITING IS THE ONLY THING THAT COUNTS AS PROGRESS. A
			// token of answer, a token of thought, a fragment of a call — the
			// three things an endpoint that is working produces, and nothing
			// else on this wire.
			if choice.Delta.Content != "" || choice.Delta.thinking() || len(choice.Delta.ToolCalls) > 0 {
				now := c.clock()
				if !lastWrite.IsZero() && now.Sub(lastWrite) > widestGap {
					widestGap = now.Sub(lastWrite)
				}
				lastWrite = now
				// The wall counts what was written and is not moved by it
				// (streamguard.go's THE WALL BOUNDS A REPLY THAT IS NOT WORKING).
				stall.progress(choice.Delta.written())
				// AND THE SAME PROGRESS IS ONE READING FOR THE CONTROLLER.
				//
				// THE TWO COUNTS ARE NOT INTERCHANGEABLE. A token of answer is
				// text on the screen and is the only thing that can reset the
				// deadline while its measured rate keeps up; a token of thought
				// is billed, streamed work that shows nothing, so it keeps the
				// stream alive and moves the phase without counting as progress
				// a person could watch disappear. A reasoning delta reported as
				// a first token is what let a stall sixty seconds into a run of
				// thought wait on a transport bound two and a half minutes away.
				//
				// AND WHAT COUNTS AS ANSWER IS THE SPLIT'S ANSWER, not the
				// channel the bytes arrived on (answer.go). A model whose
				// working comes fenced inside `content` is THINKING, so its
				// deltas are HIDDEN to the controller: reading them as visible
				// would reset the very clock that is supposed to be running
				// through a run of thought. The split decides answer from
				// working; this decides waiting.
				//
				// A TOOL CALL'S ARGUMENTS ARE THE ANSWER ARRIVING, AND THEY ARE
				// NOT THOUGHT. A fragment of a call is billed and streamed exactly
				// as answer text is, it is drawn as it forms (the forming event
				// below), and a person waiting on a `write` is waiting on the
				// answer — the file IS the reply. Thought is hidden because a
				// rescue would not have to repeat it for anybody; a call's
				// arguments are what a rescue would have to write again, which is
				// the cost the controller prices ([control.Reading.Visible]).
				// Reading them as hidden measured a ten-minute `write` against
				// how long this model THINKS, judged the "thought" pathologically
				// long, and raised a rescue that wrote eighteen thousand tokens
				// nobody kept (2026-09-10).
				visible, hidden := 0, 1
				if answerText != "" || callText != "" {
					visible, hidden = visibleProgress.add(answerText)+visibleProgress.add(callText), 0
				}
				watch.note(control.Reading{At: waitNow(), Visible: visible, Hidden: hidden})
				// AND THE SAME PROGRESS MOVES THE PHASE CLOCK, which is the
				// only thing on the wire that can tell a person the difference
				// between a model thinking and a model writing. Only the arm
				// the person is HEARING may move it: the other one's deltas are
				// held (hedge.go's one-voice rule) and a story told from them
				// would be about text nobody is reading.
				//
				// THE CLOCK IS TOLD WHAT THE SPLIT DECIDED and not what channel
				// the bytes arrived on (answer.go): a model whose working comes
				// fenced inside `content` is THINKING, and a clock that read the
				// channel would tell the person it was writing their reply. A
				// call being assembled is writing it, for the reason above.
				if watch.speaking() {
					if answerText != "" || callText != "" {
						phase.enter(PhaseWriting, "")
					} else if workingText != "" || choice.Delta.thinking() {
						phase.enter(PhaseThinking, "")
					}
					phase.wrote()
				}
			}
			if answerText != "" {
				if thinking {
					// THE FIRST WORD OF ANSWER IS WHAT ENDS A THOUGHT, and it is
					// the only thing that does: a phase that ends with the stream
					// is a phase that never finished, and a run of thought that
					// was cut off is not evidence about how long thinking takes.
					//
					// IT IS THE SPLIT'S FIRST WORD OF ANSWER (answer.go), not the
					// first byte on the content channel: a model that fences its
					// working inside `content` is still thinking, and closing the
					// phase on that byte would teach the duration clock that this
					// model deliberates for no time at all.
					lanes.NoteThought(c.modelFor(request), effortRung, c.clock().Sub(thoughtBegan), c.clock())
				}
				thinking = false
				content.WriteString(answerText)
				observer(StreamEvent{Kind: StreamDelta, Delta: answerText, Session: session})
				// AND THE JUNK STOPS HERE. The delta has already been handed to
				// the observer — a person watches text arrive and the surface
				// throws away what a cut turn streamed — but nothing past this
				// point becomes a response, so no soup is ever returned to the
				// turn loop and none of it reaches the transcript.
				if babble != nil && babble.write(answerText) {
					return soup()
				}
			}
			// AND THE WORKING IS READ THE SAME WAY, whichever channel carried
			// it. The split has already handed the person what there was to
			// hand (nothing — working is never drawn as answer); this only
			// decides whether the stream goes on.
			if workingText != "" && thoughts != nil && thoughts.write(workingText) {
				return soup()
			}
			// The run of reasoning is announced ONCE — that boundary is what a
			// surface drawing "thinking…" needs — and the text of it follows per
			// delta as StreamReasoning, for a surface that shows the thought.
			// It is not accumulated into answer Content. Its wire field and details
			// ride the event so the session can replay it as assistant metadata.
			if choice.Delta.thinking() {
				if !thinking {
					thinking, thoughtBegan = true, c.clock()
					observer(StreamEvent{Kind: StreamThinking, Session: session})
				}
				events, count := choice.Delta.reasoningEvents()
				for _, event := range events[:count] {
					event.Session = session
					if thoughtRecord != nil {
						thoughtRecord.WriteString(event.Delta)
					}
					observer(event)
					if thoughts != nil && event.Delta != "" && thoughts.write(event.Delta) {
						return soup()
					}
				}
			}
			// AND THE WORKING THE SPLIT CARVED OUT OF THE ANSWER CHANNEL rides
			// the same events, so a surface has exactly one notion of what
			// thinking looks like whether the endpoint fenced it or fielded it.
			//
			// IT CARRIES NO WIRE FIELD, AND [StreamEvent.FromAnswer] SAYS WHY:
			// this working never travelled on a reasoning field, so there is no
			// field to replay it under, and a continuation that invented one
			// would be handing the endpoint back a message it never sent.
			if workingText != "" {
				if !thinking {
					// AND IT OPENS THE DURATION CLOCK'S PHASE exactly as a
					// reasoning field does. How long a model deliberates is a
					// property of the model, not of which channel its provider
					// put the deliberation on, so a fenced thought is timed and
					// folded back like any other (answer.go, and the close above).
					thinking, thoughtBegan = true, c.clock()
					observer(StreamEvent{Kind: StreamThinking, Session: session})
				}
				if thoughtRecord != nil {
					thoughtRecord.WriteString(workingText)
				}
				observer(StreamEvent{Kind: StreamReasoning, Delta: workingText, FromAnswer: true, Session: session})
			}
			// STEPS ANOTHER PROGRAM ALREADY RAN are handed up as they finish,
			// in order with the words around them ([StreamStepsRan]).
			if len(choice.Delta.Steps) > 0 {
				observer(StreamEvent{Kind: StreamStepsRan, Delta: string(choice.Delta.Steps), Session: session})
			}
			for _, fragment := range choice.Delta.ToolCalls {
				// One call finishing is worth saying before the whole message
				// does, so a consumer can start on it. The marshal is per
				// completed call rather than per token, which is the budget this
				// loop has for work.
				if ready, complete := tools.add(fragment); complete {
					observeToolCallReady(observer, session, ready)
				}
				// And the call this fragment GREW, after any call it closed:
				// the two events are about different calls, and a forming
				// event for the successor must not land before its
				// predecessor was announced ready.
				observeToolCallForming(observer, session, &tools)
			}
			if choice.FinishReason != nil {
				finishReason = *choice.FinishReason
			}
		}
	}
	if !decoder.done && finishReason == "" {
		cut := &StreamCut{Reason: CutTruncated}
		c.stampCut(ctx, cut, served, began, stall.tokens())
		cut.Rerouted = c.noteCutProvider(ctx, c.modelFor(request), served)
		c.noteLaneOutcome(c.modelFor(request), served, cut.Reason.word(), false)
		c.releaseEndpoint(ctx, c.modelFor(request))
		c.record(recordFacts{
			ctx: ctx, request: request, knobs: knobs, stream: true,
			began: logBegan, status: httpResponse.StatusCode, served: served, err: cut,
			response: response, reasoningTokens: reasoningTokens,
			ttft: firstTokenAfter(began, firstToken),
		})
		c.settle(ctx, c.modelFor(request), response, cut.Reason.word(), content.Len(), knobs.trace)
		return nil, false, cut
	}
	response.Choices = []ai.Choice{{Index: 0, FinishReason: finishReason, Message: ai.Message{
		Role:      "assistant",
		Content:   []ai.ContentPart{{Type: "text", Text: content.String()}},
		ToolCalls: tools.assembled(),
	}}}
	// An explicit failure is not the clean end below: do not promote its
	// reasoning to an answer or announce its last tool as a complete instruction.
	if err := c.terminalResponseError(ctx, request, knobs, response, served); err != nil {
		c.record(recordFacts{
			ctx: ctx, request: request, knobs: knobs, stream: true,
			began: logBegan, status: httpResponse.StatusCode, served: served, err: err,
			response: response, reasoningTokens: reasoningTokens,
			ttft: firstTokenAfter(began, firstToken),
		})
		c.settle(ctx, c.modelFor(request), response, receiptRefusalReason, content.Len(), knobs.trace)
		return nil, false, err
	}
	knobs.trace.usageObservation.outputObserved = true
	// The last call has no successor to close it, so the clean end of the stream
	// does. This runs only past the decode loop's error returns: a stream that
	// died mid-call announces nothing, because the fragment it stopped on may be
	// half an instruction.
	for _, ready := range tools.flush() {
		observeToolCallReady(observer, session, ready)
	}
	// AND THE SPLIT'S OWN LAST ACT, only here — the stream is over, so the
	// question now has an answer it will not have to take back (answer.go).
	//
	// Whatever was withheld against a fence that never completed: a `<th`
	// at the end of the last delta is text the model wrote, and the person gets
	// it rather than losing it to a tag that was never coming.
	if heldAnswer, heldWorking := split.flush(); heldAnswer != "" || heldWorking != "" {
		if heldAnswer != "" {
			content.WriteString(heldAnswer)
			observer(StreamEvent{Kind: StreamDelta, Delta: heldAnswer, Session: session})
		}
		if heldWorking != "" {
			observer(StreamEvent{Kind: StreamReasoning, Delta: heldWorking, FromAnswer: true, Session: session})
		}
	}
	// AND NOTHING ELSE. A response that asked for nothing and said nothing has
	// said nothing: its working stays working and is never handed over as the
	// answer (answer.go's third fact).
	response.Choices[0].Message.Content[0].Text = content.String()
	// The rate is measured over the GENERATION window — first token to last —
	// and not over the call, so the wait to be served is charged to TTFT once
	// rather than to both figures. A stream that never produced a token is
	// still a sighting: its TTFT is the whole call, which is exactly the
	// complaint a person has about it.
	generation := c.clock()
	// THE REPLY FINISHED, SO ITS LENGTH IS EVIDENCE. It is the whole request —
	// the wait to be served plus the writing — because that is what the wall
	// bounds, and it is recorded whatever the routing preference says
	// (velocity.go's [Client.noteRun]).
	// AND THE BASE ITSELF IS READ, ONCE (#433). Whether it named the lane that
	// served this answer is what tells this build whether a routing preference
	// reaches its wire at all — the one reading there is, and prefcarry.go says
	// what it cannot tell apart.
	c.notePrefsFromAnswer(ctx, served)
	if knobs.trace == nil || !knobs.trace.connectionRecovered {
		c.noteRun(c.modelFor(request), served, generation.Sub(began))
	}
	noteServed(ctx, served, c.noteEndpointAffinity(ctx, c.modelFor(request), served, response.Usage))
	// Local connectivity says nothing about the speed of the serving provider.
	if knobs.trace == nil || !knobs.trace.connectionRecovered {
		if !firstToken.IsZero() {
			c.noteVelocity(
				c.modelFor(request),
				served,
				firstToken.Sub(began),
				outputTokens(response, content.String()),
				generation.Sub(firstToken),
				widestGap,
				settledFrom(ctx, response.Usage),
			)
		} else {
			c.noteVelocity(c.modelFor(request), served, generation.Sub(began), 0, 0, 0, settledFrom(ctx, response.Usage))
		}
	}
	// A reply that is the model's own tool grammar as text ends the call as a
	// cut even though every stream bound was met: the endpoint answered 200 and
	// served something no reader of it can use. The row carries the cut, and
	// the money is still banked — the provider counted these tokens whether or
	// not the answer was language. It sits on BOTH epilogues or on neither,
	// exactly as the learning below: the leak is a property of the endpoint,
	// not of the transport that carried it.
	if cut := c.machineryCut(ctx, request, response, served, began, stall.tokens()); cut != nil {
		c.record(recordFacts{
			ctx: ctx, request: request, knobs: knobs, stream: true,
			began: logBegan, status: httpResponse.StatusCode, served: served, err: cut,
			response: response, reasoningTokens: reasoningTokens,
			ttft: firstTokenAfter(began, firstToken),
		})
		// Through the answered door, for the reason the whole-body twin gives.
		c.billAnswered(ctx, c.modelFor(request), response, content.Len(), knobs.trace)
		return nil, false, cut
	}
	// A RESCUE IS NOT THE TURN UNTIL IT READS AS LANGUAGE. The hedge used
	// to accept the first arm that closed, and F20 persisted the mojibake
	// that arrived after a 429. The check is here, before StreamFinished,
	// so a corrupt rescue leaves as a failed arm and never as a response.
	if cut := c.rescuedStreamCut(ctx, request, response, served, began, stall.tokens()); cut != nil {
		c.record(recordFacts{
			ctx: ctx, request: request, knobs: knobs, stream: true,
			began: logBegan, status: httpResponse.StatusCode, served: served, err: cut,
			response: response, reasoningTokens: reasoningTokens,
			ttft: firstTokenAfter(began, firstToken),
		})
		// A rescue that is not language was still paid for, so it goes through
		// the answered door too.
		c.billAnswered(ctx, c.modelFor(request), response, content.Len(), knobs.trace)
		return nil, false, cut
	}
	// PAST EVERY GUARD, SO THIS LANE SERVED — the recovery half of the quality
	// axis, on both epilogues for the reason the guard above sits on both: the
	// standing belongs to the endpoint and not to the transport that carried it.
	servedReason, servedWell := answerOutcome(response)
	c.noteLaneOutcome(c.modelFor(request), served, servedReason, servedWell)
	if servedWell {
		c.noteWorkload(request, knobs, response, reasoningTokens)
	}
	// What the answer itself taught, read before the row is written so the row
	// can carry it — the same reading [Client.completionInOnePiece] makes about the
	// same fact.
	// It belongs on BOTH paths or on neither: the ceiling that a thinking pass
	// eats is a property of the model, not of the transport that carried it, and
	// leaving it off the streamed path is how a fix landed at one seam gets
	// silently un-landed by a change of default at another.
	learned := c.learnFromAnswer(c.modelFor(request), request, response)
	relearned = len(learned) > 0
	c.record(recordFacts{
		ctx: ctx, request: request, knobs: knobs, stream: true,
		began: logBegan, status: httpResponse.StatusCode, served: served,
		response: response, reasoningTokens: reasoningTokens, learned: learned,
		reasoning: builtString(thoughtRecord),
		ttft:      firstTokenAfter(began, firstToken),
	})
	// Both paths or neither, exactly as the learning above: a streamed answer
	// is billed by the provider the same way a whole-body one is, and a ledger
	// blind to one of the two transports is a ledger nobody can reconcile.
	c.billAnswered(ctx, c.modelFor(request), response, content.Len(), knobs.trace)
	finished = true
	observer(StreamEvent{Kind: StreamFinished, Session: session})
	return response, relearned, nil
}

// isEventStream reports whether a response body is server-sent events, from the
// only thing that can say so before a byte of it is read.
//
// A STREAM MUST DECLARE ITSELF, and the ambiguous answer is "not a stream". The
// SSE specification requires `text/event-stream` and every router that speaks it
// sends it, so requiring it costs nothing real; what it buys is that a response
// which says nothing about its type is parsed as a whole completion, which is
// the shape it almost certainly is and the behaviour that existed before any of
// this. The alternative reading loses a real answer silently — the SSE decoder
// finds no frames in a JSON body and hands back an empty reply for a call that
// was paid for — and a silent empty answer is the worst failure in this file.
//
// Sniffing the body instead was considered and rejected: the first byte cannot
// be read until it arrives, and the read that waits for it would happen before
// the stall watch is armed, which is a gap in exactly the bound this whole
// change exists to close.
//
// Everything but the media type is read leniently: a `charset` parameter, odd
// spacing and any capitalisation are the same stream.
func isEventStream(contentType string) bool {
	media := strings.TrimSpace(strings.ToLower(contentType))
	if semicolon := strings.IndexByte(media, ';'); semicolon >= 0 {
		media = strings.TrimSpace(media[:semicolon])
	}
	return media == "text/event-stream"
}

// observeToolCallReady announces one whole tool call. The call rides as JSON
// because the consumer is code: a gloss would be a second, lossier vocabulary
// for something the wire already spells exactly once.
//
// A call that will not marshal is dropped rather than announced empty. Nothing
// is lost by that — the response's own ToolCalls() carries it a moment later,
// and this event promises only earliness, never delivery.
func observeToolCallReady(observer StreamObserver, session string, call ai.ToolCall) {
	payload, err := json.Marshal(call)
	if err != nil {
		return
	}
	observer(StreamEvent{Kind: StreamToolCallReady, Delta: string(payload), Session: session})
}

// observeToolCallForming says the call the last fragment grew is still growing.
//
// It is raised for EVERY fragment, including the ones that carry only an id or
// only a name, because "the model has started asking for something" is the first
// thing worth saying and it is exactly what those fragments mean. Nothing is
// marshaled and nothing is parsed: the accumulator already holds the text, and
// half-sent arguments are not JSON to parse anyway.
func observeToolCallForming(observer StreamObserver, session string, tools *toolCallAccumulator) {
	forming, open := tools.current()
	if !open {
		return
	}
	observer(StreamEvent{
		Kind:    StreamToolCallForming,
		Delta:   forming.Args,
		Session: session,
		Index:   forming.Index,
		ID:      forming.ID,
		Tool:    forming.Name,
	})
}

// StreamComplete performs one streaming completion over a single user prompt.
// It mirrors the SDK's channel contract exactly so the harness's stream pump is
// unchanged.
func (c *Client) StreamComplete(ctx context.Context, prompt string, options ...ai.Option) (<-chan ai.StreamChunk, <-chan error) {
	ctx = WithPlanOverflowGuard(ctx)
	chunks := make(chan ai.StreamChunk)
	errs := make(chan error, 1)

	go func() {
		defer close(chunks)
		defer close(errs)
		// The consumer is ranging over two channels it did not spawn. A fault
		// here must reach it as an error, not as a dead process.
		defer func() {
			if recovered := recover(); recovered != nil {
				select {
				case errs <- guard.Note("provider/stream", recovered):
				default:
				}
			}
		}()

		if ctx.Value(quoteBudgetContextKey{}) != nil {
			errs <- ErrQuoteUnsupported
			return
		}
		messages := []ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: prompt}}}}
		request, err := c.newRequest(messages, append(append([]ai.Option(nil), options...), ai.WithStream()))
		if err != nil {
			errs <- err
			return
		}
		request.Stream = true
		// Retrying happens entirely before the first byte of the stream is
		// handed over, so a reconnect can never duplicate delivered chunks.
		// The same unconditional close the streamed door arms, for the same
		// reason: this path returns on four errors and writes no row on any of
		// them (calllog.go's [callTrace.open]).
		rawKnobs := knobsFrom(ctx)
		defer func() {
			c.closeOpenAttempt(ctx, rawKnobs.trace, endedBy(ctx))
			rawKnobs.trace.finishAttempt()
		}()
		httpResponse, err := c.sendShaped(ctx, request, rawKnobs, true)
		if err != nil {
			errs <- err
			return
		}
		defer httpResponse.Body.Close()
		if httpResponse.StatusCode >= 400 {
			payload, _ := io.ReadAll(io.LimitReader(httpResponse.Body, maxErrorPeek))
			errs <- apiError(httpResponse.StatusCode, payload)
			return
		}

		decoder := newSSEDecoder(httpResponse.Body)
		response := &ai.Response{}
		began := logNow()
		var terminalErr error
		finished := false
		failedFinish := false
		defer func() {
			if finished && terminalErr == nil && !failedFinish {
				rawKnobs.trace.usageObservation.outputObserved = true
			}
			c.record(recordFacts{ctx: ctx, request: request, knobs: rawKnobs, stream: true,
				began: began, status: httpResponse.StatusCode, response: response, err: terminalErr})
			if finished && terminalErr == nil && !failedFinish {
				c.billAnswered(ctx, c.modelFor(request), response, rawKnobs.trace.usageObservation.outputBytes, rawKnobs.trace)
			} else {
				c.settle(ctx, c.modelFor(request), response, receiptTornReason, rawKnobs.trace.usageObservation.outputBytes, rawKnobs.trace)
			}
		}()
		for {
			wire, err := decoder.DecodeChunk()
			if err != nil {
				if errors.Is(err, io.EOF) && (decoder.done || finished) {
					finished = true
				} else {
					terminalErr = err
					if errors.Is(err, io.EOF) {
						terminalErr = io.ErrUnexpectedEOF
					}
					errs <- fmt.Errorf("decode stream: %w", terminalErr)
				}
				return
			}
			if response.ID == "" {
				response.ID = wire.ID
			}
			rawKnobs.trace.usageObservation.observeUsage(wire.Usage)
			if wire.Usage != nil {
				response.Usage, _ = wire.Usage.mergeInto(response.Usage, 0)
			}
			chunk := ai.StreamChunk{ID: wire.ID, Object: wire.Object, Created: wire.Created, Model: wire.Model, Usage: wire.Usage.usage()}
			for _, choice := range wire.Choices {
				rawKnobs.trace.usageObservation.observeDelta(choice.Delta)
				if choice.FinishReason != nil {
					finished = true
					failedFinish = failedFinish || strings.EqualFold(strings.TrimSpace(*choice.FinishReason), "error")
				}
				chunk.Choices = append(chunk.Choices, ai.StreamDelta{Index: choice.Index,
					Delta: ai.MessageDelta{Role: choice.Delta.Role, Content: choice.Delta.Content}, FinishReason: choice.FinishReason})
			}
			select {
			case <-ctx.Done():
				terminalErr = ctx.Err()
				errs <- terminalErr
				return
			case chunks <- chunk:
			}
		}
	}()

	return chunks, errs
}

func (c *Client) newHTTPRequest(ctx context.Context, request *ai.Request, body []byte, stream bool) (*http.Request, error) {
	return c.newHTTPRequestAt(ctx, request, body, stream, c.config.BaseURL)
}

func (c *Client) newHTTPRequestAt(ctx context.Context, request *ai.Request, body []byte, stream bool, baseURL string) (*http.Request, error) {
	if c.config.deniesDataCollection(baseURL) {
		if baseURL == c.config.BaseURL {
			body = ensureDataCollectionDeny(body)
		} else {
			// The original body can have a tool schema with the same field name.
			body = rewriteDataCollection(body, true)
		}
	} else if baseURL != c.config.BaseURL && c.config.deniesDataCollection(c.config.BaseURL) {
		// A plan overflow can reuse a body built for the original door.
		body = rewriteDataCollection(body, false)
	}
	endpoint := strings.TrimSuffix(strings.TrimSpace(baseURL), "/") + "/chat/completions"
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	apiKey, err := c.apiKeyNow()
	override := strings.TrimSpace(request.APIKeyOverride)
	if override != "" {
		apiKey, err = override, nil
	}
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	c.applyRequestIdentity(httpRequest)
	if err := openFactoryJob(httpRequest); err != nil {
		return nil, err
	}
	if apiKey != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+apiKey)
	}
	c.noteRequestCredential(ctx, apiKey, override != "")
	if stream {
		httpRequest.Header.Set("Accept", "text/event-stream")
	}
	// The header half of cache affinity. Routers that ignore the body field
	// still honour a session header, and a router that honours neither is
	// unharmed by an extra one.
	key := CacheKeyFrom(ctx)
	transient := transientMessages(ctx)
	if key != "" && !transient {
		httpRequest.Header.Set("X-Session-Affinity", key)
		// OpenRouter's documented session key makes a successful cold call
		// sticky too; prompt_cache_key alone waits for an observed cache hit.
		// The old header remains for gateways that already consume it.
		httpRequest.Header.Set("X-Session-Id", routingSessionID(key))
	}
	// The Go plan refuses a request without a conversation identity, even
	// before it looks at the bearer. The cache lineage is that identity for a
	// session or a leaf; an auxiliary call with no lineage still gets this
	// client's own stable one rather than a 400.
	if c.requiresGoPlanSession() {
		session := key
		if transient {
			session = fmt.Sprintf("%s-%x", c.sessionID, requestSessionSeq.Add(1))
		} else if session == "" {
			session = c.sessionID
		}
		httpRequest.Header.Set("x-opencode-session", routingSessionID(session))
	}
	return httpRequest, nil
}

// requiresGoPlanSession reports whether this client talks to the Go plan
// subscription. It is read from the configured source rather than guessed from
// the address, because another service may share a host.
func (c *Client) requiresGoPlanSession() bool {
	return strings.EqualFold(strings.TrimSpace(c.config.SourceID), "opencode-go")
}

// applyRequestIdentity gives every request this client builds the product's
// own name and adds the router's attribution only on the router. Keeping both
// decisions together matters because a late receipt is still this client's
// request: if it has a second header path, it can silently identify as Go or
// carry one service's ranking headers and bearer to a different service.
func (c *Client) applyRequestIdentity(request *http.Request) {
	if request == nil {
		return
	}
	request.Header.Set("User-Agent", DirectUserAgent)
	applyFactoryJob(request)
	// THE HINT AND NOT THE PREFERENCE ANSWER. These headers are read by one
	// machine's ranking page and by nothing else, so the question really is
	// "is this that machine" (prefcarry.go says why every other site moved).
	if c.shippedRouterHint() {
		ApplyAttribution(request.Header)
	}
}

// shippedRouterHint reports whether this client is talking to THE SHIPPED
// ROUTER, recognised by its hostname or by a model spelled `openrouter/…`.
//
// IT IS A HINT ABOUT ONE MACHINE AND IT IS NOT A DECISION ABOUT ANY BEHAVIOUR.
// It was named `isOpenRouter` and it WAS the decision — whether a routing
// preference went on the wire, whether a lane was measured, whether a probe was
// bought — and every one of those is now [Client.carriesPreferences], which is
// what the base itself answered (prefcarry.go, issue #433). A capability
// decided by where a base lives rather than by what it answers is the defect
// class #373 and #433 both closed, and a reader who mistakes this for the
// decision would reopen it.
//
// WHAT IS LEFT TO IT IS THE TWO THINGS THAT REALLY ARE ABOUT THAT ONE MACHINE:
// the attribution headers OpenRouter's own ranking page reads
// ([Client.newHTTPRequest]), and the choice of this adapter's transport over
// the SDK's ([Client.ExecuteToolCallLoop]). Neither is a preference and neither
// is a claim about lanes.
func (c *Client) shippedRouterHint() bool {
	return strings.Contains(strings.ToLower(c.config.BaseURL), "openrouter.ai") ||
		strings.HasPrefix(normalizeModel(c.config.Model), "openrouter/")
}

// adaptiveCompletionTimeout accounts for reasoning and output tokens being
// generated serially. It scales at one second per 64 requested tokens, keeps
// the old five-minute timeout as its floor, and caps wedged calls at 15 minutes.
func adaptiveCompletionTimeout(maxTokens int, configuredFloor time.Duration) time.Duration {
	const (
		floor   = 5 * time.Minute
		ceiling = 15 * time.Minute
	)
	if configuredFloor < floor {
		configuredFloor = floor
	}
	scaled := time.Duration(maxTokens/64) * time.Second
	if scaled < configuredFloor {
		scaled = configuredFloor
	}
	if scaled > ceiling {
		return ceiling
	}
	return scaled
}

// APIError is one refusal from the model provider, with the two things about it
// that are facts rather than prose: the status it came back under, and — when
// the body decoded — the provider's own sentence about why.
//
// It exists because the only carrier those facts ever had was the formatted
// string, and everything downstream that wanted to say something honest about a
// failure had to go mining in it. A room row that reads "API error (404):
// {"error":{"message":"No endpoints found ...\"sh\"..." is that mining not
// happening: a JSON blob delivered to a person as an explanation. With the
// message in a field, the sentence a reader gets is composed from parts rather
// than cut out of transport.
//
// Error() keeps its OPENING byte-for-byte. That is deliberate and load-bearing:
// the harness's provider-error taxonomy recovers a status code by reading the
// text, so a rewording of the `API error (404): …` head would silently disable
// rate-limit and transient-failure retries. What may be added is a tail, and
// [APIError.upstream] is the only thing that adds one.
//
// ── THE MEASURED FAILURE THAT PUT Provider AND Raw ON HERE ──────────────────
//
// SWE-Marathon run s2, 22:45 UTC: a turn died with the whole of what anybody
// was ever told being `error: after 3 retries: API error (400): Provider
// returned error`. That sentence names no provider, carries no upstream body,
// and left five hours of a benchmark's budget unspent with NOTHING in the
// session journal to autopsy — no error row, no endpoint, no status. "Provider
// returned error" is OpenRouter saying that somebody ELSE refused, and the
// somebody and the refusal are both in the JSON it sent: `error.metadata`
// carries `provider_name` and `raw`, and this client threw them away.
type APIError struct {
	// ReasoningUnsupported is a permanent model capability refusal.
	ReasoningUnsupported bool
	// Status is the refusal's HTTP status, or the normalized gateway failure
	// for an in-band error that supplied no status of its own.
	Status int
	// Message is the provider's error text or a description of its terminal
	// failure marker. When it could not be decoded, Body carries it whole.
	Message string
	// Body is the undecoded payload, kept so nothing is lost when the provider
	// answered with something this client does not know the shape of.
	Body string
	// Provider is the UPSTREAM the router handed this request to, exactly as
	// OpenRouter spells it in `error.metadata.provider_name`. It is EMPTY when
	// the router refused on its own account, and that emptiness is a fact rather
	// than a gap — see [APIError.OurRequest].
	Provider string
	// Raw is the upstream's own answer, out of `error.metadata.raw`, clipped to
	// [maxRawClip]. It is the sentence that says what the 400 actually was, and
	// it is the one thing "Provider returned error" never contains.
	Raw string
	// Routing says the ROUTER emptied the endpoint set for this request — a
	// list, a policy, a price ceiling or a demand left it nothing to ask — so
	// another machine or another model can serve the same bytes. It is decided
	// ONCE, by the refusal classifier at the refusal door (refusalobject.go,
	// [Client.refuseUpstream]), and carried here so that nobody downstream has
	// to decide it again from the sentence: it is the difference between "try
	// somewhere else" and "our own request is wrong", which [APIError.OurRequest]
	// and internal/taxonomy both read.
	Routing bool
	// Account says the list that emptied the set is the ACCOUNT'S OWN — a
	// privacy switch, a paid-training guardrail, a standing ignore list — which
	// is true of every model rather than of this one. It is only ever set beside
	// Routing: the MOVE is the same (somewhere else), and what it adds is which
	// list, for the ledger and for the journal line.
	Account bool
	// Withdrawn says THE ROUTER NO LONGER CARRIES THIS MODEL. The machines are
	// fine and the request is fine; the id is gone, so there is no machine to
	// rotate to and no shape to relax, and the only move is another model.
	//
	// Before it, such a 404 was indistinguishable from an emptied set and spent
	// the whole transport budget buying three more identical refusals (#838).
	Withdrawn bool
	// Overflow says the request DID NOT FIT the model's window.
	//
	// IT IS DECIDED FROM STRUCTURE AT THIS DOOR AND NOWHERE ELSE. A seven-branch
	// regex over the provider's prose used to answer it in internal/session, and
	// it ran AFTER the verdict was computed and returned before the verdict could
	// be read — a string deciding what a typed classification had already
	// answered. What sets it now is the request-too-large status and the error
	// envelope's own `code`, with the sentence kept only as a hint for a body
	// that carries neither ([overflowRefusal]).
	Overflow bool
	// Context facts are optional evidence, parsed once at the refusal boundary.
	ContextLimit  int
	InputTokens   int
	OutputTokens  int
	Local         bool
	BudgetChanged bool
	// Code is the error envelope's `code`, as text. The router types that field
	// as a number, as a string, and sometimes omits it, so it is normalised here
	// once rather than decoded at each reader.
	Code string
	// Payment, PlanPaused and PlanUnavailable are the three billing facts the
	// refusal door classified from the vendor's numeric code. They travel on the
	// refusal so the response boundary does not classify the same body again.
	Payment         bool
	PlanPaused      bool
	PlanUnavailable bool
	// OrgDoor says THE ORGANIZATION'S MODEL DOOR wrote this refusal, in its own
	// sentence, for a person to read (orgdoor.go). It is read off the error
	// envelope's [DoorKey] field, never off the sentence.
	OrgDoor bool

	// The transient path keeps these classifications after dropping payloads.
	redactedAccountRefusal bool
	redactedExpiredKey     bool
	redactedFromUpstream   bool
}

// Error keeps the SDK's exact error phrasing, and names the upstream when the
// router told us there was one.
func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	message := strings.TrimSpace(e.Message)
	if message == "" {
		message = e.Body
	}
	return fmt.Sprintf("API error (%d): %s%s", e.Status, message, e.upstream())
}

// upstream is the short tail Error() adds when the router named who refused: the
// provider's name, and the FIRST SENTENCE of what it said. It is one sentence
// rather than the clip because this string is read by a person on one line of a
// terminal — the whole of Raw is on the journal's error row, where an autopsy
// looks for it.
func (e *APIError) upstream() string {
	if e == nil || strings.TrimSpace(e.Provider) == "" {
		return ""
	}
	said := firstSentence(e.Raw)
	if said == "" {
		return " (via " + e.Provider + ")"
	}
	return " (via " + e.Provider + ": " + said + ")"
}

// FromUpstream reports that THE ENDPOINT THE ROUTER CHOSE is what refused, not
// the router. It is the presence of a provider name and nothing else: OpenRouter
// puts `provider_name` in the metadata exactly when it is relaying somebody
// else's refusal, and leaves it out when it is answering for itself.
//
// It is the distinction that decides whether another endpoint is worth asking.
func (e *APIError) FromUpstream() bool {
	return e != nil && (e.redactedFromUpstream || strings.TrimSpace(e.Provider) != "")
}

// UpstreamFault reports that THE NAMED ENDPOINT FAILED ON ITS OWN ACCOUNT: it
// was asked, it answered, and its answer was a fault of its own (5xx). It is the
// one relayed refusal that names a lane worth steering the SAME request away
// from on its next attempt: a relayed 4xx is that endpoint's reading of the
// request, which the next endpoint may read the same way, and a 429 is pacing
// with its own patience (retry.go).
//
// It lives here because a status is a fact only this package and the taxonomy
// may read; a caller asks the question and never the number.
func (e *APIError) UpstreamFault() bool {
	return e.FromUpstream() && e.Status >= 500
}

// OurRequest reports that THE REQUEST IS WHAT IS WRONG, so no endpoint will do
// better with it.
//
// IT IS A SHAPE, NEVER A STATUS LIST. A 4xx that named an upstream is that
// upstream's refusal and another one may well serve it; a 4xx that named nobody
// is the router reading our own bytes and saying no, and asking again — anywhere
// — spends the deadline to be told the same thing. 429 is excluded because it is
// pacing rather than a verdict on the request, and it has its own patience
// (retry.go).
//
// AND A ROUTING REFUSAL IS NOT OURS EITHER ([APIError.Routing]). It names no
// upstream for the same reason our own malformed bytes name none — nobody was
// asked — and that is the only thing the two have in common: this one is a
// list or a setting that emptied the set, and the measured turn of 2026-09-10
// ended on "the request itself was refused" because the two were read as one.
func (e *APIError) OurRequest() bool {
	if e == nil {
		return false
	}
	if e.ReasoningUnsupported {
		return true
	}
	// AN EMPTY ACCOUNT IS OURS TO STOP WHOEVER WAS ASKED, so this is read
	// before the two "nobody was asked" answers below. A payment refusal is a
	// fact about the account rather than about one upstream or one list, and
	// walking to another machine spends the identical refusal again.
	if e.AccountCannotPay() {
		return true
	}
	if e.FromUpstream() || e.Routing {
		return false
	}
	return e.Status >= 400 && e.Status < 500 && e.Status != http.StatusTooManyRequests
}

// AccountCannotPay reports the terminal authenticated-account refusal shared
// by connect and the live transport. It reads the original body, never Error's
// formatted sentence, so a plain pacing 429 cannot become terminal by wording
// added inside this process.
func (e *APIError) AccountCannotPay() bool {
	return e != nil && (e.redactedAccountRefusal || paymentrefusal.Matches(e.Status, []byte(e.Body)))
}

// KeyExpired reports the service refusing the key as expired: a 401 whose
// sentence says so (OpenRouter answers `API key expired.`). It is a fact read
// off the wire, stamped here so no caller reads the status for itself; the
// balance read spells the same fact off its own routes (internal/credits).
func (e *APIError) KeyExpired() bool {
	if e == nil {
		return false
	}
	switch e.Status {
	case http.StatusUnauthorized:
		return e.redactedExpiredKey || strings.Contains(strings.ToLower(e.Message+" "+e.Body), "expired")
	}
	return false
}

// RefusalFrom recovers the provider's refusal from anywhere in an error chain,
// which is how a caller several wraps away asks the two questions above rather
// than grepping the sentence.
func RefusalFrom(err error) (*APIError, bool) {
	var refusal *APIError
	if errors.As(err, &refusal) && refusal != nil {
		return refusal, true
	}
	return nil, false
}

// RoutingRefusal reports that an error is the router saying NOTHING IT CAN
// REACH will serve this request as it stands — and that somewhere else still
// can: another machine once the list comes off, another model after that. It is
// the typed fact [APIError.Routing] carries, asked from anywhere in a chain.
//
// A SPENT LADDER IS NOT ONE. [RefusalError] is what the endpoint ladder returns
// once it has relaxed the request, dropped the ceiling and walked the fallback
// models without an answer; it wraps the router's last refusal, and reading
// THAT as somewhere left to go would send a caller round the whole ladder again
// to be told the same thing. What it carries is a diagnosis for a person.
func RoutingRefusal(err error) bool {
	var spent *RefusalError
	if errors.As(err, &spent) {
		return false
	}
	refusal, ok := RefusalFrom(err)
	return ok && refusal.Routing
}

// firstSentence is the readable head of an upstream body: its first sentence, or
// its first line when it punctuates nothing. A body that is JSON all the way down
// has no sentence in it and answers with its clipped head, which is still more
// than "Provider returned error" ever said.
func firstSentence(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if line, _, found := strings.Cut(raw, "\n"); found {
		raw = strings.TrimSpace(line)
	}
	if head, _, found := strings.Cut(raw, ". "); found {
		raw = strings.TrimSpace(head) + "."
	}
	if len(raw) > maxSentenceClip {
		raw = strings.TrimSpace(raw[:maxSentenceClip]) + "…"
	}
	return raw
}

// errorBody is the shape a refusal arrives in, read for the one field anybody
// downstream can use.
//
// It is declared here rather than reusing the SDK's ai.ErrorResponse, and that
// is a fix rather than a preference: ai.ErrorDetail types `code` as a string,
// OpenRouter sends it as a number, and json.Unmarshal fails the WHOLE object on
// that one field. So every OpenRouter refusal — the routing 404s, which are the
// ones a person most needs explained — fell through to the raw-payload arm and
// arrived as a JSON blob with the readable sentence trapped inside it. Reading
// only the field that is used, and leaving the rest as raw bytes, is what makes
// the message reachable regardless of what a provider types its own codes as.
type errorBody struct {
	Error struct {
		Message string          `json:"message"`
		Code    json.RawMessage `json:"code,omitempty"`
		// Door is who wrote this error when it was not a provider: the
		// organization's model door writes [OrganizationDoor] here (orgdoor.go).
		// A provider never sends it, so its absence is the ordinary case.
		Door string `json:"door,omitempty"`
		// Metadata is the router's own dialect and is decoded leniently, for
		// [pacedProviderName]'s reason: a provider that shapes its errors
		// differently simply leaves these empty and behaves exactly as it did
		// before they were read. `raw` is typed as raw JSON because upstreams
		// send it both ways — a string of their body, and their body itself.
		Metadata struct {
			ProviderName string          `json:"provider_name"`
			Raw          json.RawMessage `json:"raw,omitempty"`
		} `json:"metadata"`
	} `json:"error"`
	// Some providers put the sentence at the top level instead.
	Message string `json:"message"`
}

// maxRawClip bounds the upstream body kept on a refusal and written to the
// journal's error row. An upstream can answer with a whole HTML page, and a
// transcript line is not the place for one; two kilobytes is several paragraphs
// of any real provider error and is bounded enough to sit on every failed call.
const maxRawClip = 2 << 10

// maxAPIErrorScrubBody bounds exact-secret work at semantic ingress. The Codex
// transport's error bodies are small; larger bodies belong to media roads and
// are scrubbed by each output sink if somebody elects to write them.
const maxAPIErrorScrubBody = 8 << 20

// maxSentenceClip bounds the ONE SENTENCE a person is shown. It is a line in a
// terminal beside a status code, not a report.
const maxSentenceClip = 160

// apiError decodes one refusal into its parts, the upstream's included.
//
// THE UPSTREAM IS THE POINT. "Provider returned error" is a sentence about
// nothing until it says which provider and what they said, and both are in the
// metadata OpenRouter already sends (see [APIError]).
func apiError(status int, payload []byte) error {
	// SEMANTIC INGRESS REMOVES ONLY CREDENTIALS THIS PROCESS KNOWS. A diagnostic
	// that happens to resemble an sk-key or a bearer remains byte-for-byte what
	// the provider said; the call log, debug record and other output sinks keep
	// the broader shape scrub that protects files a person may share.
	if len(payload) <= maxAPIErrorScrubBody {
		payload = trace.ScrubRegistered(payload)
	}
	failure := &APIError{Status: status, Body: string(payload)}
	var decoded errorBody
	if err := json.Unmarshal(payload, &decoded); err == nil {
		if message := strings.TrimSpace(decoded.Error.Message); message != "" {
			failure.Message = message
		} else {
			failure.Message = strings.TrimSpace(decoded.Message)
		}
		failure.Provider = strings.TrimSpace(decoded.Error.Metadata.ProviderName)
		failure.Raw = clipRaw(decoded.Error.Metadata.Raw)
		failure.Code = envelopeCode(decoded.Error.Code)
		failure.OrgDoor = decoded.Error.Door == OrganizationDoor
	}
	// THE ONE SHAPE THAT NEEDS NO DOOR. Every other structural fact on this error
	// depends on what the CLIENT knows — whether this base routes, whether the
	// catalog carries the model — and is stamped at the refusal door
	// (refusalobject.go's [Client.markRefusal]). "It did not fit" depends on
	// nothing but the refusal itself, so it is answered where the refusal is
	// built and is therefore true of every APIError this build makes, including
	// the ones a stream raises in-band.
	failure.Overflow = overflowRefusal(status, failure.Code, failure.Message, failure.Raw)
	if status == http.StatusBadRequest && refusesReasoning(payload) {
		failure.ReasoningUnsupported = true
	}
	readContextLimit(failure)
	return failure
}

// envelopeCode normalises the error envelope's `code` to text. The router types
// it as a number, as a string, and sometimes omits it — which is why [errorBody]
// takes it as raw JSON — so the three spellings are folded here, once, rather
// than at each reader.
func envelopeCode(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	return strings.TrimSpace(strings.Trim(string(raw), `"`))
}

// clipRaw reads the upstream's own body out of the metadata, whichever of the
// two shapes it arrived in, and bounds it.
func clipRaw(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	text := string(raw)
	// A quoted string is the common shape — the upstream's body, escaped — and it
	// is unquoted so the journal carries prose rather than an escaped blob. A
	// value that is not a string is kept exactly as it was sent.
	var quoted string
	if err := json.Unmarshal(raw, &quoted); err == nil {
		text = quoted
	}
	text = strings.TrimSpace(text)
	if len(text) > maxRawClip {
		text = strings.TrimSpace(text[:maxRawClip]) + "…"
	}
	return text
}

// refusedWirePreferences reads the object that actually left. Cooldowns can
// expire while a refusal travels back, so rebuilding this from the live ledger
// would turn our own transmitted veto into an account exclusion.
func refusedWirePreferences(response *http.Response) *providerPrefs {
	if response == nil || response.Request == nil || response.Request.GetBody == nil {
		return nil
	}
	body, err := response.Request.GetBody()
	if err != nil {
		return nil
	}
	defer body.Close()
	var sent struct {
		Provider *providerPrefs `json:"provider"`
	}
	if json.NewDecoder(body).Decode(&sent) != nil {
		return nil
	}
	return sent.Provider
}
