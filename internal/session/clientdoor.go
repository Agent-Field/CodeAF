package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/claudemodel"
	account "github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory/jobctx"
	lanes "github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/roles"
)

type modelAccount struct {
	id         string
	key        string
	address    string
	door       string
	overflow   string
	planPaused string
	optional   bool
}

// modelClientPool is the account boundary shared by a conversation and every
// production child it creates. The whole account is the key: source identity,
// bearer, bound billing door, overflow answer, and whether a blank bearer is
// an explicit capability. The policy fields make a live settings change mint
// a client with the new spending answer instead of reusing the old adapter.
// Sharing the pool keeps a task worker from falling back to whichever adapter
// its parent happened to be using when the worker was constructed.
type modelClientPool struct {
	mu      sync.Mutex
	config  Config
	seat    string
	clients map[modelAccount]Completer
}

func newModelClientPool(config Config, model string, client Completer) *modelClientPool {
	pool := &modelClientPool{config: config, seat: strings.TrimSpace(model), clients: make(map[modelAccount]Completer)}
	pool.clients[accountFor(config, model)] = client
	return pool
}

// seatedModel is THE ONE PLACE A MODEL BECOMES A DIFFERENT MODEL, and it
// exists for one state: a profile with no default-provider key and a connected
// service carrying the conversation. ANY PART A SERVICE CANNOT FILL FALLS TO
// THE MODEL ALREADY IN THE SEAT. The default service must be the set's first
// member, because an unqualified model falls to that member; resolving both
// names before changing either keeps the address, bearer and wire slug together
// in one call.
// The caller holds p.mu so the live seat and service set are one snapshot.
func (p *modelClientPool) seatedModel(model string) string {
	model = strings.TrimSpace(model)
	seat := strings.TrimSpace(p.seat)
	if seat == "" || seat == model {
		return model
	}
	services := p.config.Sources.OrDefault(p.config.APIKey, p.config.BaseURL)
	if !strings.EqualFold(services.Default().Source.ID, modelsource.DefaultID) {
		return model
	}
	service, _ := services.For(model)
	if !strings.EqualFold(service.Source.ID, modelsource.DefaultID) || modelServiceCanAnswer(service) {
		return model
	}
	seated, _ := services.For(seat)
	if seated.Source.ID == "" || strings.EqualFold(seated.Source.ID, modelsource.DefaultID) || !modelServiceCanAnswer(seated) {
		return model
	}
	return seat
}

func modelServiceCanAnswer(service modelsource.Connected) bool {
	return strings.TrimSpace(service.Key) != "" || service.Source.KeyOptional
}

// ServesModel answers whether one of these services can take a call on model:
// the service the model's id resolves to ([modelsource.Set.For], which reads a
// service prefix such as `openrouter/` off the id) holds a key, or is one that
// needs none. It is the pool's own test ([modelServiceCanAnswer]) opened to the
// run's model API (internal/provider/modelapi), which decides the same question
// for a program's call and may not answer it a second way: a program that
// names a model this machine cannot reach is answered on the run's work seat
// instead, and the pool and the API must agree about what cannot be reached.
func ServesModel(sources modelsource.Set, model string) bool {
	model = strings.TrimSpace(model)
	if model == "" || sources.Empty() {
		return false
	}
	service, _ := sources.For(model)
	return service.Source.ID != "" && modelServiceCanAnswer(service)
}

// servesModel is [ServesModel] over this conversation's own services, read live
// under the lock the surface moves them under ([Agent.SetSources],
// [Agent.SetAPIKey]), so a key pasted after the run began counts for its next
// call.
func (a *Agent) servesModel(model string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return ServesModel(a.config.Sources.OrDefault(a.config.APIKey, a.config.BaseURL), model)
}

// setSeat moves the one live fallback beside the source snapshot. A model
// chosen after launch must carry the next turn; construction-time config is a
// receipt of how the conversation opened, not an answer about where it sits.
func (p *modelClientPool) setSeat(model string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.seat = strings.TrimSpace(model)
	p.mu.Unlock()
}

// clientFor resolves model and its wire slug from one snapshot, then reuses or
// constructs the adapter for that complete account. Construction opens no
// connection, so holding the lock prevents two simultaneous children from
// minting two adapters and, more importantly, two competing lane-prober seams.
func (p *modelClientPool) clientFor(model string) (Completer, string, string, modelAccount, error) {
	client, wire, called, want, _, err := p.clientWithService(model)
	return client, wire, called, want, err
}

// clientWithService is [modelClientPool.clientFor] with the connection the
// account was read from. The account names the key the adapter was chosen
// for, but a key handed to the live adapter afterwards
// ([modelClientPool.setDefaultKey]) is the one its next header carries, so it
// says which provider a request is on and never which credential it carried
// ([observeSentCredential]).
func (p *modelClientPool) clientWithService(model string) (Completer, string, string, modelAccount, modelsource.Connected, error) {
	if p == nil {
		return nil, "", "", modelAccount{}, modelsource.Connected{}, errNoCompleter
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	model = p.seatedModel(model)
	configured := p.config.clientConfig(model, providerTimeout)
	service := p.config.serviceFor(model)
	want := accountForService(service)
	if client := p.clients[want]; client != nil {
		return client, configured.Model, model, want, service, nil
	}
	client, err := newProviderClient(p.config, model)
	if err != nil {
		return nil, "", model, modelAccount{}, modelsource.Connected{}, err
	}
	p.clients[want] = client
	return client, configured.Model, model, want, service, nil
}

// serviceNext is the connection the pool's next call on model would be made
// through, read from the same snapshot and seat [modelClientPool.clientFor]
// reads, and constructing nothing.
func (p *modelClientPool) serviceNext(model string) modelsource.Connected {
	service, _ := p.serviceAndModelNext(model)
	return service
}

func (p *modelClientPool) serviceAndModelNext(model string) (modelsource.Connected, string) {
	if p == nil {
		return modelsource.Connected{}, strings.TrimSpace(model)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.config.serviceAndModelFor(p.seatedModel(model))
}

// setSources moves the pool to a freshly resolved profile and forgets every
// adapter whose complete account is no longer present. Before an evicted
// provider can remain reachable through a call already holding its interface,
// its bearer is cleared; a removed key may not leave the process again.
func (p *modelClientPool) setSources(sources modelsource.Set) {
	if p == nil || sources.Empty() {
		return
	}
	p.mu.Lock()
	p.config.Sources = sources
	keep := make(map[modelAccount]bool)
	for _, service := range sources.All() {
		keep[accountForService(service)] = true
	}
	var evicted []Completer
	for account, client := range p.clients {
		if !keep[account] {
			delete(p.clients, account)
			evicted = append(evicted, client)
		}
	}
	p.mu.Unlock()
	for _, client := range evicted {
		if keyed, ok := unwrapCompleter(client).(interface{ SetAPIKey(string) error }); ok {
			_ = keyed.SetAPIKey("")
		}
	}
}

func (p *modelClientPool) setDefaultKey(key string) error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	old := accountForService(p.config.Sources.OrDefault(p.config.APIKey, p.config.BaseURL).Default())
	p.config.APIKey = key
	p.config.Sources = p.config.Sources.WithDefaultKey(key)
	next := accountForService(p.config.Sources.OrDefault(p.config.APIKey, p.config.BaseURL).Default())
	current := p.clients[old]
	if current != nil {
		delete(p.clients, old)
	}
	p.mu.Unlock()
	if current == nil {
		return nil
	}
	inner := unwrapCompleter(current)
	if keyed, ok := inner.(interface{ SetAPIKey(string) error }); ok {
		if err := keyed.SetAPIKey(key); err != nil {
			return err
		}
	}
	p.mu.Lock()
	p.clients[next] = inner
	p.mu.Unlock()
	return nil
}

func accountFor(config Config, model string) modelAccount {
	service := config.serviceFor(model)
	return accountForService(service)
}

func accountForService(service modelsource.Connected) modelAccount {
	overflow := ""
	if service.Overflow != nil {
		overflow = strings.TrimSpace(service.Overflow.Address)
	}
	return modelAccount{
		id: strings.ToLower(strings.TrimSpace(service.Source.ID)), key: service.Key,
		address: strings.TrimSpace(service.Address), door: strings.TrimSpace(service.Door.ID),
		overflow: overflow, planPaused: strings.TrimSpace(service.PlanPaused), optional: service.Source.KeyOptional,
	}
}

// routingInForce is the row THIS SESSION'S calls answer to: its own where a
// caller handed one down, and the row installed in this process otherwise.
//
// It is the same rule the adapter applies one layer down
// ([provider.Client.routingChoice]) and it is stated here because the gates on
// this side have to agree with it — a lane beat that stayed running because a
// launch snapshot said `latency` would be measuring endpoints for a person who
// has since turned routing off.
func (c Config) routingInForce() provider.RoutingStrategy {
	if strings.TrimSpace(string(c.Routing)) != "" {
		return c.Routing
	}
	return provider.RoutingNow()
}

// fallbacksNow is the fallback chain for a client built now:
// [Config.ModelFallbacksNow] when the launch installed it, else the chain read
// at launch. Every client a session builds reads it, the automation judge's
// included, so a provider connected after launch reaches them all.
func (c Config) fallbacksNow() []string {
	if c.ModelFallbacksNow != nil {
		return c.ModelFallbacksNow()
	}
	return c.ModelFallbacks
}

// newProviderClient is construction shared by New and a live cross-service
// switch. The same routing and fallback seams must survive replacement; a
// second, smaller constructor would silently change how the next turn runs.
func newProviderClient(config Config, model string) (*provider.Client, error) {
	settings := config.clientConfig(model, providerTimeout)
	// AN EMPTY ROW HERE IS NOBODY HAVING CHOSEN, and that is what a launch from
	// a profile leaves behind: the client then reads the row this process
	// installed, live, on every call ([Config.Routing] says why). A caller that
	// really carries a row of its own still hands it down and still wins.
	settings.Routing = provider.StaticRouting(config.Routing)
	settings.Fallbacks = config.fallbacksNow()
	settings.NearestModels = config.NearestModels
	client, err := provider.NewClient(settings)
	if err != nil {
		return nil, err
	}
	provider.InstallLaneProber(client, func(string) bool { return someoneIsWatching() })
	return client, nil
}

// unwatched reports a session nobody is reading as it runs: a factory step or
// a headless launch, never an interactive one. Its calls carry
// [provider.WithUnwatched].
func (c Config) unwatched() bool {
	return !c.Interactive && (c.Unattended || c.Headless)
}

// installSessionClient is the construction-time write of the completer every
// request from this agent crosses. Keeping the field behind this file means no
// caller can hand the raw conversation adapter to code that later pins another
// account's model onto it.
func (a *Agent) installSessionClient(client Completer, config Config) {
	a.client = sessionCompleter{
		inner:    client,
		cacheKey: a.cacheKey,
		// A task child waits out provider pacing while a watched conversation
		// does not. An unwatched session (factory step or headless launch) and
		// its non-interactive children also stretch their give-up deadline
		// without changing role or routing. The wrapper is per Agent even when
		// the adapter underneath is shared, so this posture cannot leak from
		// one side to the other.
		patient:   config.InTask,
		unwatched: config.unwatched(),
		pacing:    config.pacing,
		// The field is spelled as the OFF state so a zero Config keeps the
		// reply guard. Stamping it on the per-Agent wrapper also keeps one
		// child's choice from changing another request on the shared adapter.
		unguarded: config.ReplyGuardOff,
	}
}

// manageClient gives a public session the account pool its construction-time
// adapter belongs to. It runs before the Agent is published, so no lock is
// needed around these initial facts.
func (a *Agent) manageClient(config Config) {
	a.managedClient = true
	a.clientAccount = accountFor(config, config.Model)
	initial := a.client
	if wrapper, ok := initial.(sessionCompleter); ok {
		initial = wrapper.inner
	}
	a.clientPool = newModelClientPool(config, config.Model, initial)
}

// childClient resolves the adapter a new production child starts with. The raw
// fallback exists only for the scripted-completer seam used by tests; a managed
// session always answers from the account pool before the child is constructed.
func (a *Agent) childClient(config Config) (Completer, modelAccount, *modelClientPool, bool, error) {
	if a == nil {
		return nil, modelAccount{}, nil, false, errNoCompleter
	}
	a.mu.Lock()
	managed, pool, current := a.managedClient, a.clientPool, a.client
	a.mu.Unlock()
	if !managed || pool == nil {
		return unwrapCompleter(current), modelAccount{}, nil, false, nil
	}
	client, _, _, resolved, err := pool.clientFor(config.Model)
	return client, resolved, pool, true, err
}

// setDefaultClientKey updates the adapter behind an existing first-run
// session. The caller holds a.mu while it updates the matching config facts.
func (a *Agent) setDefaultClientKey(key string) error {
	inner := unwrapCompleter(a.client)
	if a.managedClient && a.clientPool != nil {
		return a.clientPool.setDefaultKey(key)
	}
	if keyed, ok := inner.(interface{ SetAPIKey(string) error }); ok {
		return keyed.SetAPIKey(key)
	}
	return nil
}

// setClientCacheKeyLocked moves a fork hand's request wrapper to its new
// lineage. The caller holds a.mu while it updates the Agent's matching key.
func (a *Agent) setClientCacheKeyLocked(key string) {
	if wrapper, ok := a.client.(sessionCompleter); ok {
		wrapper.cacheKey = key
		a.client = wrapper
	}
}

// hasClient reports whether this Agent has any request road at all.
func (a *Agent) hasClient() bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hasClientLocked()
}

// hasClientLocked is [Agent.hasClient] for a caller already holding a.mu.
func (a *Agent) hasClientLocked() bool { return a.client != nil }

// modelRoutingCompleter is the only completer view of a live Agent that may
// leave this file. A caller may pin any model onto it; the wrapper reads that
// choice and resolves the model's account before forwarding the request.
type modelRoutingCompleter struct{ agent *Agent }

func (c modelRoutingCompleter) CompleteWithMessages(ctx context.Context, messages []ai.Message, options ...ai.Option) (*ai.Response, error) {
	var request ai.Request
	for _, option := range options {
		if err := option(&request); err != nil {
			return nil, err
		}
	}
	model := strings.TrimSpace(request.Model)
	if model == "" {
		model = c.agent.Model()
	}
	return c.agent.completeWithModel(ctx, purposeInherited, messages, model, options...)
}

// routedCompleter returns a completer safe to hand to a package that chooses a
// model later. It returns nil when there is no underlying request road, keeping
// conditional tools absent rather than installing a wrapper that always fails.
func (a *Agent) routedCompleter() Completer {
	if !a.hasClient() {
		return nil
	}
	return modelRoutingCompleter{agent: a}
}

// beltRunCompleter returns the completer a run's worker seats are built on. A
// `/task` under the bash belt hands the run engine this conversation's
// account-aware view, so each seat's request resolves the model its crew picked
// back through this conversation's account pool rather than pinning whichever
// adapter the conversation happened to hold.
//
// IT IS ALWAYS A VISIBLE COMPLETER, unlike [Agent.routedCompleter], which
// answers nil so a conditional tool can be absent: the run road has no such
// option — a seat with no provider is a task that cannot run — and a
// conversation whose client is truly gone is answered by a call that refuses
// rather than by a worker built on a keyless client.
func (a *Agent) beltRunCompleter() Completer {
	return modelRoutingCompleter{agent: a}
}

// fallbackModels reads the adapter's own ordered chain without exposing that
// adapter to the caller.
func (a *Agent) fallbackModels(model string) []string {
	models, _ := a.modelFallbackChain(model)
	return models
}

// modelFallbackChain reads the optional model-chain capability behind the
// client door. The bool preserves #858's distinction between a completer that
// offers an empty bounded chain and one that has no chain capability at all,
// without letting the turn loop bypass account-aware client routing.
func (a *Agent) modelFallbackChain(model string) ([]string, bool) {
	models, ok := a.rawModelFallbackChain(model)
	if !ok || !a.hasGoogleData() {
		return models, ok
	}
	return a.filterGoogleSafeModels(models), true
}

func (a *Agent) rawModelFallbackChain(model string) ([]string, bool) {
	if a == nil {
		return nil, false
	}
	a.mu.Lock()
	client := a.client
	a.mu.Unlock()
	chain, ok := client.(modelChain)
	if !ok {
		return nil, false
	}
	return chain.FallbackModels(model), true
}

// probeClientLanes asks the optional prober without exposing the conversation
// completer. False means this completer has no probing DOOR at all — a test
// double, a refusing completer, a build wired to no router.
//
// TRUE IS NOT "A PROBE WAS BOUGHT" AND NEVER WAS. Every gate that could refuse
// one is inside the call — the speed guard, the routing row, the pool's own
// pacing, the prober's budget, a frontier with nothing on it — and this returns
// before any of them is asked. What it reports is whether there was anything to
// ask (sessionCompleter forwards, so a built agent always has one).
func (a *Agent) probeClientLanes(ctx context.Context, model string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	client := a.client
	a.mu.Unlock()
	prober, ok := client.(laneProber)
	if !ok {
		return false
	}
	prober.ProbeLanes(ctx, model)
	return true
}

// rebindClientLocked moves a managed session to the account its current model
// names. On a construction failure it installs a refusing completer instead of
// retaining the old client: no later request may escape through a removed
// service merely because its replacement could not be built.
func (a *Agent) rebindClientLocked(model string) {
	if !a.managedClient {
		return
	}
	inner, _, _, want, err := a.clientPool.clientFor(model)
	if want == a.clientAccount {
		return
	}
	if err != nil {
		inner = unavailableCompleter{err: err}
	}
	if wrapper, ok := a.client.(sessionCompleter); ok {
		wrapper.inner = inner
		a.client = wrapper
	} else {
		a.client = inner
	}
	a.clientAccount = want
}

// completerFor resolves the account from the model being called, not from the
// model the conversation happens to be using. The retained client is reused
// when those are the same account; another service gets one cached adapter of
// its own, wrapped with this session's cache lineage and patience.
//
// THIS IS THE ONLY DOOR THAT MAY PUT A MODEL OVERRIDE ON A SESSION REQUEST. An
// override changes only the slug in the request; choosing the client here first
// is what changes the address and bearer with it.
func (a *Agent) completerFor(model string) (Completer, string, string, error) {
	client, wire, called, _, err := a.completerWithService(model)
	return client, wire, called, err
}

// completerWithService is [Agent.completerFor] with the connection the chosen
// adapter's account was resolved from, in the same locked step that chose it.
// An unmanaged session (the scripted-completer seam) has no account, and
// answers the zero connection: nothing is known about its credential.
func (a *Agent) completerWithService(model string) (Completer, string, string, modelsource.Connected, error) {
	if a == nil {
		return nil, "", "", modelsource.Connected{}, errNoCompleter
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.client == nil {
		return nil, "", "", modelsource.Connected{}, errNoCompleter
	}
	if !a.managedClient {
		configured := a.config.clientConfig(model, providerTimeout)
		return a.client, configured.Model, model, modelsource.Connected{}, nil
	}
	inner, wire, called, want, service, err := a.clientPool.clientWithService(model)
	if err != nil {
		return nil, "", called, modelsource.Connected{}, err
	}
	if want == a.clientAccount {
		return a.client, wire, called, service, nil
	}
	if wrapper, ok := a.client.(sessionCompleter); ok {
		wrapper.inner = inner
		return wrapper, wire, called, service, nil
	}
	return inner, wire, called, service, nil
}

// ── THE CREDENTIAL A REQUEST WAS SENT WITH ──────────────────────────────────
//
// A refusal of a key belongs to the key that was refused, and the only value
// that says which key a request carried is the bearer its adapter wrote into
// the request's header. The pool's account names the key the adapter was
// chosen for, but a key handed to that live adapter afterwards
// ([modelClientPool.setDefaultKey]) travels in the header instead; reading the
// settings names whatever was connected while the request was in flight. Both
// blamed a new key for an old key's 401 and held the new key back for the rest
// of the task. So the stamp is taken by the adapter, from the bearer it
// snapshotted for each attempt's header ([provider.Client.ObserveRequestCredential]),
// and this door only tells the adapter which domain to print it in and hands
// the print on (config.CrewDispatch says the rest).

// sentConnection is one request's dispatch fact: the provider its account is
// on and the one-way print of the credential it carried. An empty print is
// UNPRINTED — nothing can say which credential travelled — and a caller treats
// it as naming none, never as naming "no key".
type sentConnection struct {
	provider string
	sent     account.CrewDispatch
}

// observeSentCredential is ctx with observe told the dispatch fact of every
// request client writes for this call, each attempt's own and in order, so
// the last one told is the last one sent. Only an adapter that can report
// its own header is asked; any other leaves the call unprinted.
//
// A SIGN-IN IS NEVER PRINTED. Codex's transport replaces the header with
// tokens it loads and refreshes per request ([codexauth.Client]), so neither
// the bearer this adapter wrote nor the tokens on disk are provably the ones
// that travelled; the refusal stays unprinted, and only a recorded sign-in
// after it can lift it. A request that names a bearer of its own
// ([ai.Request.APIKeyOverride]) did not carry the account's credential, and
// is unprinted too rather than named against the account.
//
// AND A CALL NESTED INSIDE THIS ONE IS NOT THIS CALL. The observer is taken
// off the context handed on, and the adapter reports only its own requests.
func observeSentCredential(ctx context.Context, client Completer, service modelsource.Connected, observe func(sentConnection)) context.Context {
	ctx = context.WithValue(ctx, dispatchObserverKey{}, (func(sentConnection))(nil))
	id := strings.ToLower(strings.TrimSpace(service.Source.ID))
	adapter, ok := unwrapCompleter(client).(interface {
		ObserveRequestCredential(context.Context, string, func(provider.RequestCredential)) context.Context
	})
	if id == "" || !ok {
		return ctx
	}
	domain := account.CrewCredentialDomain(id)
	if id == "codex" {
		domain = ""
	}
	return adapter.ObserveRequestCredential(ctx, domain, func(seen provider.RequestCredential) {
		fact := sentConnection{provider: id}
		if !seen.Override {
			fact.sent = account.CrewDispatch{Cred: seen.Digest}
		}
		observe(fact)
	})
}

// sentConnectionOf is the dispatch fact a request through service WOULD carry:
// the print of the account's own key, in the domain the adapter prints its
// header in. It predicts the next call; it never stamps a sent one. A sign-in
// is unprinted here for the same reason it is at the header.
func sentConnectionOf(profileDir string, service modelsource.Connected) sentConnection {
	id := strings.ToLower(strings.TrimSpace(service.Source.ID))
	if id == "" {
		return sentConnection{}
	}
	out := sentConnection{provider: id}
	if id != "codex" {
		out.sent = account.CrewDispatchOf(profileDir, service)
	}
	return out
}

// nextSentConnection is the dispatch fact the next request on model would be
// made with: the pool's own account for it, which is the adapter the next call
// would be handed — not the profile's settings, which can have moved ahead of
// a pool that was never told. An unmanaged session knows nothing.
func (a *Agent) nextSentConnection(model string) sentConnection {
	if a == nil {
		return sentConnection{}
	}
	a.mu.Lock()
	managed, pool, profileDir := a.managedClient, a.clientPool, a.config.ProfileDir
	a.mu.Unlock()
	if !managed || pool == nil {
		return sentConnection{}
	}
	return sentConnectionOf(profileDir, pool.serviceNext(model))
}

// dispatchObserverKey carries the one callback a crew seat's call is told its
// dispatch fact through ([withDispatchObserver]).
type dispatchObserverKey struct{}

// withDispatchObserver asks the door to tell observe the dispatch fact of each
// request the adapter it chooses writes for the call made under ctx, from the
// header itself ([observeSentCredential]). It is a seat's own narrow seam:
// nothing but the fact crosses it, never the adapter or its key.
func withDispatchObserver(ctx context.Context, observe func(sentConnection)) context.Context {
	if observe == nil {
		return ctx
	}
	return context.WithValue(ctx, dispatchObserverKey{}, observe)
}

func dispatchObserverOf(ctx context.Context) func(sentConnection) {
	observe, _ := ctx.Value(dispatchObserverKey{}).(func(sentConnection))
	return observe
}

// ── EVERY REQUEST SAYS WHAT IT IS FOR ───────────────────────────────────────
//
// callPurpose is what one request this package makes is FOR, in the word the
// model-call log files it under (internal/provider's [provider.WithCallTag]).
//
// IT IS AN ARGUMENT AND NOT A CONTEXT VALUE, and that is the whole of the fix.
// The tag was a context value that a caller could set or forget, and nine of the
// eleven callers of this door forgot: the guardian, vision, the shaper, the
// spell-out, the intake, the planner, the designer, the handoff draft and a
// saved program's own step all reached the wire with no tag at all. That is
// 2,309 of the 2,839 untagged finishes in the ten days to 2026-09-10, and with
// them the answer to "what was this build spending that model on all night"
// . A tag that can be
// forgotten is a tag that will be, so it is spelled where it cannot be: a call
// with no purpose does not compile.
//
// AND IT IS STAMPED HERE AND NOWHERE ELSE. The turn, the ask tool and the
// errand ladder each used to stamp their own, which is three spellings of one
// fact; they pass a purpose now and this door is the only thing in the package
// that calls [provider.WithCallTag]. nohiddenwork_test.go is the law.
type callPurpose string

// The purposes that are not a role's own name. A role-resolved call passes its
// role ([Agent.callRole]) and a tool ask passes the tool, so both are derived
// rather than listed; these are the three requests that are not either.
const (
	// purposeTurn is the person's own question, answered in their conversation.
	purposeTurn callPurpose = "turn"
	// purposeTask is the same request made inside a piece of work.
	purposeTask callPurpose = "task"
	// purposeSubharness is one AI step of a saved program, which runs on the
	// program's own model rather than on any role's (subharness_env.go).
	purposeSubharness callPurpose = "subharness"
	// purposeHandoffDraft is the ceiling's draft rung: the model that has just
	// spent the turn, asked on the turn's own transcript for the document a
	// worker will finish from (checkpoint.go). It is not [roles.RoleHandoff],
	// which is the rung BELOW it — the writer that composes a brief out of the
	// digest when this one cannot be had — and naming them alike would put the
	// dearest call on the road and its cheap understudy on the same row.
	purposeHandoffDraft callPurpose = "handoff-draft"

	// ── the three roads that carry their own client ─────────────────────────
	//
	// These do not come through [Agent.completeWithNamedModel] at all: each
	// builds a [provider.Client] of a shape the door does not make — a longer
	// timeout, static routing pinned to the parent's choice, a document config
	// with its own key rule — and completes on it directly. That is a real
	// difference and not an oversight, so the answer is not to force them
	// through the door; it is to make them say the same word the door says.
	//
	// THEY REACHED THE CALL LOG WITH NO TAG AT ALL UNTIL THIS PR, which meant the
	// two slowest unattended errands this build made — a memory tidy-up (since
	// removed) and an automation's check, both of which ran while nobody was
	// there — were
	// indistinguishable from a turn that had lost its name. They carry the most
	// money per call of anything nobody is waiting for.

	// EVERY WORD IN THIS BLOCK IS A WORD THAT IS NOT A ROLE. Where a purpose IS a
	// role, the call site writes `callPurpose(roles.RoleX)` and no constant is
	// declared here — restating a role's string would be the same word in two
	// places, and the point of a small closed block is that what IS in it stands
	// out. The two below are not roles at all.
	//
	// purposeAutomationCheck is one automation watch's judgment: does what its
	// look saw meet the condition? It is the ONE DELIBERATE DIVERGENCE: the call
	// resolves on [roles.RoleSentinel], but the tag is not `sentinel`, because
	// cmd/codeaf already writes that for the resident's quorum errand and two
	// different calls under one tag is one reading of neither. That collision is
	// fixed for good by carrying [lane.Role] on the calllog record beside the
	// tag (issue #1010, whose spine is #928). The standing check this replaced
	// was tagged `standing-check`, which cmd/codeaf-replay still reads.
	purposeAutomationCheck callPurpose = "automation-check"
	// purposeDocument is a rung of the document reader — the model's own eyes on
	// a PDF the `read` tool cannot open as text. It is not a role because the
	// reader resolves its model from the document settings and never from the
	// role table (tools_doc.go).
	purposeDocument callPurpose = "document"

	// purposeInherited is the ONE PURPOSE THAT IS THE ABSENCE OF ONE, and it is
	// named so that the absence is a statement rather than a gap.
	//
	// [modelRoutingCompleter] is the view of a live agent that LEAVES this
	// package — internal/reflex and the media hands reach the wire through it —
	// and each of those callers names its own call on the context before it gets
	// here (reflex.go's "reflex"). A word stamped at this point would overwrite
	// what they said with a word about the wrapper rather than about the request,
	// so this one keeps whatever the caller already put there.
	//
	// It exists because the alternative was a law that had to KNOW about this
	// call site: a walk that tracked which function it was inside, a name to
	// compare against, and a reader for generic receivers — thirty lines of
	// apparatus to excuse one bare `""`. A named constant says the same thing in
	// the place a reader is already looking.
	purposeInherited callPurpose = ""
)

// completeWithModel is [Agent.completerFor] joined to the one wire-model
// option and to the one statement of what the call is for. Keeping the three
// inseparable makes it impossible to change a slug while accidentally retaining
// another service's address and bearer, or to reach the wire anonymously.
func (a *Agent) completeWithModel(ctx context.Context, purpose callPurpose, messages []ai.Message, model string, options ...ai.Option) (*ai.Response, error) {
	response, _, err := a.completeWithNamedModel(ctx, purpose, messages, model, options...)
	return response, err
}

// refreshResponsePatience reads the shared profile because a linked terminal
// can save the row in a different process. An empty directory is the default profile.
func (a *Agent) refreshResponsePatience() {
	account.InstallResponsePatience(a.config.ProfileDir)
}

// endpointPatience is the patience of the endpoint the next call on model goes
// to, read from the client pool's own snapshot under the pool's lock.
//
// IT NEVER TAKES THE AGENT'S LOCK. The turn loop asks it for every give-up, and
// a pause, a resume or a Close can hold a.mu while it waits on that very turn;
// a deadline that queued behind them reordered a paused job's resume
// (TestFactoryRunningJobPause). The pool is replaced under its own mutex by
// [Agent.SetSources], so this read is still free of the race it replaced.
func (a *Agent) endpointPatience(model string) float64 {
	service := a.clientPool.serviceNext(model)
	if service.Address == "" && service.Source.ID == "" && a.clientPool == nil {
		service, _ = a.liveSources().For(model)
	}
	return lanes.PatienceFor(service.Address, service.Source.ID)
}

// summaryPatience is the factor on one summary request's bound.
//
// CLAUDE CODE IS NOT A MODEL SERVER ON THE PERSON'S MACHINE. Its sentinel
// address ends in `.local`, so under `auto` it reads as local and every bound
// is stretched ten times ([lanes.LocalPatience]) — the allowance for a GPU box
// prefilling a long prompt at a hundred tokens a second. A summary through it
// is one `claude -p` to a hosted model, and the stretch made its two minutes
// twenty: on 2026-11-25 a refused turn waited all twenty on a summary that
// never came, while the app said "Still on it" and nothing else. The turn
// loop waits on this call, so it gets the hosted bound. A number the person
// wrote in `response.patience` still applies, as it does everywhere.
func summaryPatience(address, source string) float64 {
	if lanes.PatienceIsAuto() && strings.EqualFold(strings.TrimSpace(source), claudemodel.ID) {
		return 1
	}
	return lanes.PatienceFor(address, source)
}

func (a *Agent) modelAfterHealth(ctx context.Context, purpose callPurpose, model string, googleData bool) string {
	if _, paired := requestConversationModels(ctx); paired || a.foregroundModelCall(purpose) && !a.automaticModelsAllowed() {
		return model
	}
	healthy := a.healthyModel(ctx, purpose, model)
	if !googleData || a.googleModelSafe(healthy) {
		return healthy
	}
	if purpose == purposeSummary && !a.googleModelSafe(model) {
		return a.Model()
	}
	return model
}

// completeWithNamedModel keeps the model that answered attached to the same
// resolution that chose its account. Errand receipts need that identity when a
// missing default-service key moved the call onto the live seat; asking the pool
// a second time afterwards could observe a different model or source set.
func (a *Agent) completeWithNamedModel(ctx context.Context, purpose callPurpose, messages []ai.Message, model string, options ...ai.Option) (*ai.Response, string, error) {
	googleData := googleDataOnRequest(ctx, a.config.googleData)
	if googleData {
		if ctx.Value(googleDataKey{}) != true {
			// A shared adapter can belong to the parent, while the data belongs to this child.
			ctx = context.WithValue(ctx, googleDataKey{}, true)
		}
		ctx = provider.WithGoogleData(ctx)
		// Resolve substitutions before deciding which route can see the conversation.
		model = a.modelAfterHealth(ctx, purpose, model, true)
		if !a.googleModelSafe(model) {
			return nil, model, googleRouteRefusal{}
		}
	}
	ctx, quoteErr := a.withJobModelQuote(ctx)
	if quoteErr != nil {
		return nil, model, quoteErr
	}
	a.refreshResponsePatience()
	// Job ownership also covers personal manager turns and reopened stages.
	// Keep recovery on the call so shared clients retain ordinary refusals.
	if a.jobBudgetOf() != nil {
		ctx = provider.WithRefusedEffortRecovery(ctx)
	}
	if purpose == purposeTurn {
		messages = a.jobAutonomyMessages(messages)
	}
	if !googleData {
		model = a.modelAfterHealth(ctx, purpose, model, false)
	}
	var required string
	if job, ok := a.jobBudgetOf().(interface{ QuotedRetryModel() string }); ok {
		required = job.QuotedRetryModel()
		if required != "" && model != required {
			return nil, model, errors.New("the approved Factory retry model is unavailable")
		}
	}
	if purpose != purposeTurn && !a.config.dailyModelExempt(model) {
		if err := DailyLimitReached(a.config); err != nil {
			return nil, model, err
		}
	}
	if err := a.admitModelCall(ctx, model); err != nil {
		return nil, model, err
	}
	// A HELPER'S CALL IS PRICED LIKE A SEAT'S: against the crew's day cap —
	// and, made for a task, that task's limit — before it is made, and on the
	// day after. A crew seat's own call is its
	// task's guard's (taskcrew.go), and the person's turn is theirs.
	var helper *SpendGuard
	var held float64
	var reservation spendReservation
	if purpose != purposeTurn && !isCrewSeatCall(ctx) {
		task := crewTaskOf(ctx)
		if err := task.beginCall(); err != nil {
			return nil, model, err
		}
		defer task.endCall()
		if stopped := task.stoppedAction(); stopped != "" {
			// A TASK THAT STOPPED ON ITS ACTION buys no more helpers: every
			// route it could reach already said no.
			return nil, model, crewStopped{action: stopped, spend: task.stoppedOnSpend()}
		}
		helper = a.helperGuard(task)
		var err error
		if held, err = helper.before(ctx, model, messages, options, &reservation); err != nil {
			return nil, model, err
		}
		if helper != nil {
			// NOBODY WAITS ON A HELPER, so it never sits out a limit: a 429
			// comes back at once and the errand's next rung is asked.
			ctx = provider.WithoutPatientRateLimits(ctx)
		}
	}
	client, wire, called, service, err := a.completerWithService(model)
	if err != nil {
		return nil, called, err
	}
	if googleData || a.googleToolsArmed.Load() {
		safe := false
		if service.Source.ID == "" {
			safe = a.googleModelSafe(called)
		} else {
			safe = googleClientSafe(service, wire)
		}
		if !safe {
			if googleData {
				if helper != nil {
					helper.after(ctx, model, nil, held, &reservation)
				}
				return nil, called, googleRouteRefusal{}
			}
			options = append(options, withoutGoogleTools)
		}
	}
	if required != "" {
		if called != required {
			if helper != nil {
				helper.after(ctx, model, nil, held, &reservation)
			}
			return nil, called, errors.New("the approved Factory retry model is unavailable")
		}
		ctx = provider.WithRequiredModel(ctx, wire)
	}
	if _, paired := requestConversationModels(ctx); a.foregroundModelCall(purpose) && (paired || !a.automaticModelsAllowed()) && called != model {
		return nil, called, fmt.Errorf("fixed model %s is unavailable; refusing automatic substitution with %s", model, called)
	}
	// THE DISPATCH FACT IS TAKEN FROM THE HEADER THIS ADAPTER WRITES, never
	// from the account that chose it, the settings, or the answer.
	if observe := dispatchObserverOf(ctx); observe != nil {
		ctx = observeSentCredential(ctx, client, service, observe)
	}
	// THE PURPOSE BECOMES THE TAG, on the one line every request in this package
	// passes over — through [withPurpose], which is the only function in
	// internal/session that spells it, here and for the three roads that carry a
	// client of their own.
	ctx = withPurpose(ctx, purpose)
	ctx = jobctx.With(ctx, a.factoryJobID())
	// Factory calls bank returned answers at their callers. Failed attempts and
	// unmetered answers need the final receipt instead, including after Stop.
	if a.factoryJobName() != "" && provider.BillingSinkFrom(ctx) == nil {
		ctx = provider.WithFinalReceipts(provider.WithReconcile(ctx, a.reconciled))
		if pending := a.config.JobPendingSpend; pending != nil {
			ctx = provider.WithReceiptPending(ctx, pending)
		}
	}
	ctx = a.withReceiptTracking(ctx)
	ctx = provider.WithDiscardedUsage(ctx, func(served string, tag string, response *ai.Response) {
		// Full billing owners (program model APIs) already bank every transport
		// attempt. Ordinary session callers bank only the returned answer.
		if provider.BillingSinkFrom(ctx) == nil {
			if served == "" {
				served = called
			}
			a.addUsageAs(response, served, 1, tag, true, false, detachedUsageFrom(ctx))
		}
		if helper != nil {
			// The final after releases the reservation; this attempt only adds
			// what was spent, including when the retry returns an error.
			helper.after(ctx, model, response, 0)
			crewTaskOf(ctx).addHelperSpend(response)
		}
	})
	// A CALL UNDER A TOLD WINDOW IS TOLD IT HERE, at the last moment the context
	// is this package's to change (callwindow.go says why it cannot be earlier).
	// THE ONE PLACE A PICTURE BECOMES BYTES: references in the transcript are read
	// back, verified and encoded for this request alone, under its budget
	// (imageref.go). A copy is made only when a reference is present.
	actual := called
	if a.foregroundModelCall(purpose) {
		pair, _ := requestConversationModels(ctx)
		a.startConversationModelRequest(called, service.Source.ID, pair)
		ctx = provider.WithServedModel(ctx, a.servedModel)
		defer func() { a.endModelRequest(actual) }()
	}
	ctx, releaseProgress := a.withBudgetProgress(ctx, called)
	defer releaseProgress()
	if guard := a.config.ModelSpendGuard; guard != nil {
		known := false
		if guard.Price != nil {
			_, _, _, known = guard.Price(wire)
		}
		if !known {
			return nil, called, ErrSpendStopped{Action: "this model has no approved price", TaskLimit: true}
		}
		client = guard.Wrap(wire, client)
	}
	messages = materializeImageRefs(messages)
	var keepProjectReasoning func(*ai.Response, string)
	// Claude Code's working conversation can be saved by its own runner.
	// Only attach turn-scoped evidence to the transient request transport.
	if purpose == purposeTurn && !strings.EqualFold(strings.TrimSpace(service.Source.ID), claudemodel.ID) {
		ctx, messages, keepProjectReasoning = projectTaskMessages(ctx, messages)
	}
	if guard := a.config.ProjectSourceGuard; guard != nil {
		ctx = provider.WithRequestAttemptCheck(ctx, guard)
	}
	response, err := client.CompleteWithMessages(toldItsWindow(ctx), messages, append(options, ai.WithModel(wire))...)
	if isGoogleRouteRefusal(err) {
		err = googleRouteRefusal{}
	}
	if response == nil {
		// A call the daily stop cancelled carries the limit as its cause.
		if why := context.Cause(ctx); IsDailyLimit(why) {
			err = why
		}
	}
	if response != nil && response.Model != "" {
		actual = response.Model
	}
	if purpose == purposeTurn && (err != nil || response != nil && actual == called) {
		a.observeModelAvailability(called, service, err)
	}
	if err == nil && keepProjectReasoning != nil {
		keepProjectReasoning(response, actual)
	}
	err = provider.SafeModelError(ctx, err)
	if helper != nil {
		helper.after(ctx, model, response, held, &reservation)
		crewTaskOf(ctx).addHelperSpend(response)
	}
	if err != nil && response != nil && provider.QuoteBudgetFrom(ctx) != nil {
		if provider.BillingSinkFrom(ctx) == nil && response.Usage != nil {
			a.addUsageAs(response, actual, 1, string(purpose), true, false, detachedUsageFrom(ctx))
		}
		return nil, called, err
	}
	return response, called, err
}

// withPurpose stamps a purpose on a context, and it is THE ONE PLACE IN
// internal/session THAT SPELLS `provider.WithCallTag` — a law says exactly once
// (nohiddenwork_test.go).
//
// [Agent.completeWithNamedModel] calls it, so every request through the one door
// is stamped here; so do the three roads that complete on a client of their own,
// because each needs a client shape the door does not make. What those roads
// needed was never permission to write a tag: it was a door of their own that is
// the same door.
//
// AN EMPTY PURPOSE IS LEFT ALONE rather than written as a blank. A tag nobody
// stated is what the log already knows how to say nothing about, and a row
// reading `""` would be worse than one reading nothing.
func withPurpose(ctx context.Context, purpose callPurpose) context.Context {
	if purpose == "" {
		return ctx
	}
	return provider.WithCallTag(ctx, string(purpose))
}

type unavailableCompleter struct{ err error }

func (u unavailableCompleter) CompleteWithMessages(context.Context, []ai.Message, ...ai.Option) (*ai.Response, error) {
	return nil, u.err
}

// clientConfig is the ONE place this package turns a session's account into
// provider settings. internal/config assembles the key, the base URL and the
// level split; this adds what THIS session owns — how long a call may take and
// what its own catalog publishes — and nothing here ever spells an APIKey or a
// BaseURL field again.
func (c Config) clientConfig(model string, timeout time.Duration) provider.Config {
	configured := account.ClientConfigFor(c.Sources.OrDefault(c.APIKey, c.BaseURL), model)
	if c.workerWireModel != "" && model == c.Model {
		configured.Model = c.workerWireModel
	}
	configured.Timeout = timeout
	// Factory stages, their children and manager turns keep local effort repair.
	// Merely offering Factory tools does not opt an ordinary conversation in.
	configured.DropRefusedEffort = c.DropRefusedEffort || c.Stage != nil || c.JobBudget != nil
	// The catalog gate on optional knobs, and the two answers about the model's
	// reasoning profile and list price, are seams the surface resolves. A caller
	// that hands over none of them keeps today's behaviour exactly — knobs travel
	// only when explicit and nobody invents a price or a reasoning shape.
	configured.SupportsParameter = c.SupportsParameter
	configured.ReasoningProfile = c.ReasoningProfile
	if configured.ModelPrice == nil {
		configured.ModelPrice = c.ModelPrice
	}
	if configured.PricedID == nil {
		configured.PricedID = c.PricedID
	}
	configured.RouteGate = c.routeGate(model, configured.Model)
	if strings.EqualFold(strings.TrimSpace(c.serviceFor(model).Source.ID), claudemodel.ID) {
		// A TURN ON CLAUDE CODE IS CLAUDE CODE WORKING IN THIS FOLDER, so the
		// transport is told which one (internal/claudemodel's agent.go).
		kept := ""
		if c.SessionFile != "" {
			kept = filepath.Join(filepath.Dir(c.SessionFile), "claude-code-session.json")
		}
		configured.HTTPClient = claudemodel.ClientAt(claudemodel.Seat{Dir: c.Workspace, Kept: kept})
	}
	return configured
}

// serviceFor resolves the service facts needed by refusal paths that do not
// otherwise construct a client.
func (c Config) serviceFor(model string) modelsource.Connected {
	service, _ := c.serviceAndModelFor(model)
	return service
}

func (c Config) serviceAndModelFor(model string) (modelsource.Connected, string) {
	model, _ = roles.SplitEffort(model)
	return c.Sources.OrDefault(c.APIKey, c.BaseURL).For(model)
}

// wireModel removes the service segment from an id before a per-call model
// option can override the client's already-resolved default.
func (c Config) wireModel(model string) string {
	return c.clientConfig(model, 0).Model
}

// documentConfig is [Config.clientConfig] for the read_document path, with the
// seat pin dropped by internal/config rather than here. The reason belongs
// beside config.DocumentClient, which clears it for exactly this call shape,
// and this package's effort law keeps the adapter's own effort words out of a
// file that is not choosing a depth.
func (c Config) documentConfig(timeout time.Duration) provider.Config {
	return account.WithoutSeatPin(c.clientConfig(c.Model, timeout))
}
