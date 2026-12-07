package main

import (
	"context"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/sources"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/googleroute"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/home"
)

// THE LOCAL ENGINE HOSTS PERSONAL AFI'S BRAIN (AFI-ARCHITECTURE §12).
//
// The host owns the brain's private store (v3/afibrain/afi-brain.db, 0600 in
// a 0700 folder), the model Completer (afibrain_completer.go), the person's
// Google sources, and the clock that steps the Runner. appwire reaches the
// brain through [appBackend.AfiBrain], and hello offers "afi.topics" only
// while it answers.
//
// THE FACTORY SEAM. The brain (internal/afibrain/brain) and the runner
// (internal/afibrain/run) are built in their own packages, so the host
// builds them only through these package variables, which the integrator
// fills from a file of its own:
//
//	func init() {
//		newAfiBrain = func(d AfiDeps) (wire.Brain, wire.HomeWriter) { ... }
//		newAfiRunner = func(d AfiDeps, hw wire.HomeWriter) (wire.Runner, wire.Meter) { ... }
//		newAfiAgents = func(d AfiDeps) wire.AgentJobs { ... } // optional
//	}
//
// While newAfiBrain is nil the brain is off: no store is opened, no clock
// runs and hello omits afi.topics. A nil newAfiRunner hosts the brain with no
// clock.
//
// SWITCHES. Live Google polling is off until Afi mail triage is enabled.
// CODEAF_AFI_BRAIN=1 pins polling on. CODEAF_AFI_BRAIN=0 (or off, false, no)
// turns the whole host off.
// CODEAF_AFI_REPLAY=<jsonl> with CODEAF_AFI_CASSETTE=<file> replaces the live
// sources: the host builds none, hands both paths to the runner factory in
// AfiDeps, and runs the fixture's own virtual clock (afibrain_replayclock.go,
// CODEAF_AFI_REPLAY_SPEED virtual seconds a second), and plays the
// fixture's user lines through the brain before the next step. With
// CODEAF_AFI_REPLAY_LIVE=1 the replay's triage goes through the host's
// quoted Completer (a real model, real spend) instead of the cassette or
// the fixture's recorded answers.
//
// CODEAF_AFI_SHADOW=1 is shadow mode (AFI-EVAL §5, the owner's opt-in): the
// brain reads and decides on the real sources when mail triage is enabled.
// A ping is only a would-have-pinged row, agent channels are off, and each
// finished day leaves one line of counts in shadow.log beside the store (0600).
//
// The clock logs counts only, never a subject, a body, a prompt or a key.

// The brain's factories; see the file header.
var (
	newAfiBrain  func(AfiDeps) (wire.Brain, wire.HomeWriter)
	newAfiRunner func(AfiDeps, wire.HomeWriter) (wire.Runner, wire.Meter)
	newAfiAgents func(AfiDeps) wire.AgentJobs
)

// AfiDeps is what the host hands the factories.
type AfiDeps struct {
	Store     *store.Store
	Completer wire.Completer
	// Sources are the connected live sources while mail triage is on.
	Sources []ab.Source
	// Agents is nil until newAfiAgents is wired.
	Agents wire.AgentJobs
	Now    func() time.Time
	Loc    *time.Location
	// Model is the configured provider's model at start ("" when unknown);
	// the Completer reads the live one on every call.
	Model  string
	CapUSD float64
	// ReplayPath and CassettePath are set only in replay (CODEAF_AFI_REPLAY).
	ReplayPath   string
	CassettePath string
	// ReplayLive is CODEAF_AFI_REPLAY_LIVE=1: the replay's triage goes
	// through Completer, not the recorded answers.
	ReplayLive bool
	// Replay: Now is the fixture's virtual clock (afibrain_replayclock.go),
	// which afi.brain.status reports as replayAt.
	Replay bool
	// Root is the brain's private folder (shadow.log lives there).
	Root string
	// Shadow is CODEAF_AFI_SHADOW=1: read and decide, reach no one.
	Shadow bool
	// Orders is the backend's Automation store (agent channels run on
	// it); nil turns agent channels off.
	Orders *automation.Store
	// Connected lists the connected sources by id (ab.SourceGmail, ab.SourceCalendar).
	Connected func(context.Context) []string
	// OnClose registers what the host's Close must stop (a listener, a
	// cassette), in order.
	OnClose func(func())
}

const (
	afiReplayEnv   = "CODEAF_AFI_REPLAY"
	afiCassetteEnv = "CODEAF_AFI_CASSETTE"
	afiShadowEnv   = "CODEAF_AFI_SHADOW"
	// afiReplayLiveEnv=1 triages a replay through the host's Completer.
	afiReplayLiveEnv = "CODEAF_AFI_REPLAY_LIVE"
	// afiShadowLog is shadow mode's daily counts, in the brain's folder.
	afiShadowLog = "shadow.log"
	// afiCapUSD is the brain's own daily model cap (AFI-ARCHITECTURE §3).
	afiCapUSD = 0.50
	// afiStepEvery is the clock's interval, plus up to afiStepJitter.
	afiStepEvery  = 2 * time.Minute
	afiStepJitter = 20 * time.Second
	// afiStepWithin bounds one step.
	afiStepWithin = 5 * time.Minute
)

// afiRoot is the brain's private folder.
func afiRoot() string { return home.Join("v3", "afibrain") }

// afiHostOptions is everything the host reads from its surroundings.
type afiHostOptions struct {
	Root   string
	Getenv func(string) string
	// Watching resolves the current live mail triage setting.
	Watching func() bool
	// Google is the connected Google account's client and address, or an
	// error when it is not connected.
	Google func(context.Context) (*http.Client, string, error)
	// Orders is the backend's Automation store, or nil.
	Orders    func() *automation.Store
	Completer wire.Completer
	Now       func() time.Time
	Loc       *time.Location
	Model     string
	// ModelNow is the model the brain's calls resolve to right now; when set,
	// it names the model at start and afi.brain.status reads it live.
	ModelNow func() string
	// RouteNow supplies the live status and decides whether the clock may poll Google.
	RouteNow func() (model string, safe bool)
	// Setup is what the shadow week still needs (afibrain_setup.go); read by
	// afi.brain.status in shadow mode only, never in a replay.
	Setup  func(context.Context) []wire.SetupStep
	Every  time.Duration
	Jitter func() time.Duration
	Logf   func(format string, args ...any)
}

// afiHost is a running brain.
type afiHost struct {
	store  *store.Store
	brain  wire.Brain
	cancel context.CancelFunc
	done   chan struct{}
	closed atomic.Bool
	once   sync.Once

	watching func() bool
	refresh  chan struct{}

	mu           sync.Mutex
	stopWatching context.CancelFunc
	// closers are what the factories registered (AfiDeps.OnClose), run
	// after the clock stops, last first.
	closers []func()
	// modelNow is afiHostOptions.ModelNow.
	modelNow func() string
	routeNow func() (string, bool)
	// setup is afiHostOptions.Setup in shadow mode, else nil.
	setup func(context.Context) []wire.SetupStep
}

// afiOff reads the off switch.
func afiOff(getenv func(string) string) bool {
	switch strings.ToLower(strings.TrimSpace(getenv(config.AfiMailTriageEnv))) {
	case "0", "off", "false", "no":
		return true
	}
	return false
}

// afiShadow reads the shadow switch.
func afiShadow(getenv func(string) string) bool { return afiSwitchOn(getenv(afiShadowEnv)) }

// afiSwitchOn reads an on switch.
func afiSwitchOn(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "on", "true", "yes":
		return true
	}
	return false
}

// startAfiHost starts the brain, or answers nil when it is off. The store and
// the brain are ready when it returns, so hello can offer them; the sources,
// the runner and its clock start behind it, because reaching Google can take
// a network round trip the app's first screen must not wait for.
func startAfiHost(o afiHostOptions) (*afiHost, error) {
	if o.Getenv == nil {
		o.Getenv = os.Getenv
	}
	if newAfiBrain == nil || afiOff(o.Getenv) {
		return nil, nil
	}
	if o.Watching == nil {
		o.Watching = config.AfiMailTriageOn
	}
	if afiSwitchOn(o.Getenv(config.AfiMailTriageEnv)) {
		o.Watching = func() bool { return true }
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Loc == nil {
		o.Loc = time.Local
	}
	if o.Logf == nil {
		o.Logf = log.Printf
	}
	var replayClock *afiReplayClock
	replay := strings.TrimSpace(o.Getenv(afiReplayEnv))
	if replay != "" {
		// The fixture's clock replaces the wall's for the store, the brain
		// and the runner. A fixture that can't be read keeps the wall clock;
		// the runner factory reports it.
		if times, err := afiReplayTimes(replay); err == nil && len(times) > 0 {
			replayClock = newAfiReplayClock(times, afiReplaySpeed(o.Getenv), o.Now)
			o.Now = replayClock.Now
		}
	}
	st, err := store.Open(o.Root)
	if err != nil {
		return nil, err
	}
	// One clock for the whole brain: a replay's virtual time reaches the
	// store's own writes (asks, posts, the home chat) as well as the steps.
	st.SetClock(o.Now)
	h := &afiHost{store: st, done: make(chan struct{}), modelNow: o.ModelNow, routeNow: o.RouteNow}
	if replay == "" {
		h.watching = o.Watching
		h.refresh = make(chan struct{}, 1)
	}
	if o.ModelNow != nil {
		o.Model = o.ModelNow()
	}
	deps := AfiDeps{Store: st, Completer: o.Completer, Now: o.Now, Loc: o.Loc, Model: o.Model, CapUSD: afiCapUSD,
		Root: o.Root, Shadow: afiShadow(o.Getenv), OnClose: h.onClose}
	if deps.Shadow && replay == "" {
		h.setup = o.Setup
	}
	if replay != "" {
		deps.ReplayPath, deps.CassettePath = replay, strings.TrimSpace(o.Getenv(afiCassetteEnv))
		deps.Replay = replayClock != nil
		deps.ReplayLive = afiSwitchOn(o.Getenv(afiReplayLiveEnv))
	}
	if o.Orders != nil {
		deps.Orders = o.Orders()
	}
	if deps.ReplayPath == "" && o.Google != nil {
		// Standing orders look up their connections when the person asks to
		// use them. This lookup is independent of the background mail clock.
		google := o.Google
		deps.Connected = func(ctx context.Context) []string {
			if client, _, err := google(ctx); err == nil && client != nil {
				return []string{ab.SourceGmail, ab.SourceCalendar}
			}
			return nil
		}
	}
	if newAfiAgents != nil {
		deps.Agents = newAfiAgents(deps)
	}
	brain, writer := newAfiBrain(deps)
	if brain == nil {
		h.runClosers()
		_ = st.Close()
		return nil, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.brain, h.cancel = brain, cancel
	guard.Go("app/afi-start", func() {
		defer close(h.done)
		h.startRunner(ctx, o, deps, writer, replayClock)
	})
	return h, nil
}

// startRunner keeps a replay on its own clock and hands live polling to the
// settings-controlled loop.
func (h *afiHost) startRunner(ctx context.Context, o afiHostOptions, deps AfiDeps, writer wire.HomeWriter, replay *afiReplayClock) {
	if newAfiRunner == nil {
		return
	}
	if deps.ReplayPath == "" {
		h.runLive(ctx, o, deps, writer)
		return
	}
	runner, _ := newAfiRunner(deps, writer)
	if runner == nil || ctx.Err() != nil {
		return
	}
	clock := newAfiClock(o)
	clock.Step = func(ctx context.Context, now time.Time) (wire.StepResult, error) {
		return runner.Step(ctx, ab.ScopePersonal, now)
	}
	var stop func()
	if replay != nil {
		stop = startAfiReplayClock(replay, clock)
	} else {
		stop = startAfiClock(clock)
	}
	<-ctx.Done()
	stop()
}

// Refresh wakes live polling after a settings write. Cancellation reaches a
// step in hand before Refresh returns, and the runner drains in the background.
func (h *afiHost) Refresh() {
	if h == nil || h.watching == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed.Load() {
		return
	}
	if !h.watching() && h.stopWatching != nil {
		h.stopWatching()
	}
	select {
	case h.refresh <- struct{}{}:
	default:
	}
}

// watchContext serializes the start decision with Refresh so turning the
// setting off cannot miss a clock that's about to start.
func (h *afiHost) watchContext(ctx context.Context) context.Context {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed.Load() || !h.watching() {
		return nil
	}
	watch, cancel := context.WithCancel(ctx)
	h.stopWatching = cancel
	return watch
}

func (h *afiHost) runLive(ctx context.Context, o afiHostOptions, deps AfiDeps, writer wire.HomeWriter) {
	// The no-source runner binds the status meter even before mail triage
	// is enabled or Google is connected.
	newAfiRunner(deps, writer)
	if o.Google == nil {
		return
	}
	for ctx.Err() == nil {
		watch := h.watchContext(ctx)
		if watch == nil {
			select {
			case <-h.refresh:
			case <-ctx.Done():
			}
			continue
		}
		hadSources := h.runLiveClock(watch, o, deps, writer)
		h.endWatch()
		if hadSources && ctx.Err() == nil {
			newAfiRunner(deps, writer)
		}
	}
}

// endWatch releases the live clock's context once its clock has stopped.
func (h *afiHost) endWatch() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopWatching()
	h.stopWatching = nil
}

func (h *afiHost) runLiveClock(watch context.Context, o afiHostOptions, deps AfiDeps, writer wire.HomeWriter) bool {
	var runner wire.Runner
	clock := newAfiClock(o)
	clock.Step = func(ctx context.Context, now time.Time) (wire.StepResult, error) {
		if ctx.Err() != nil || !h.watching() {
			return wire.StepResult{}, nil
		}
		if len(deps.Sources) == 0 {
			live := afiGoogleSources(watch, o)
			if len(live) == 0 || ctx.Err() != nil || !h.watching() {
				return wire.StepResult{}, nil
			}
			deps.Sources = live
			runner, _ = newAfiRunner(deps, writer)
		}
		if runner == nil || ctx.Err() != nil || !h.watching() {
			return wire.StepResult{}, nil
		}
		return runner.Step(ctx, ab.ScopePersonal, now)
	}
	clock.run(watch)
	return len(deps.Sources) > 0
}

func newAfiClock(o afiHostOptions) afiClock {
	every := o.Every
	if every <= 0 {
		every = afiStepEvery
	}
	jitter := o.Jitter
	if jitter == nil {
		jitter = func() time.Duration { return rand.N(afiStepJitter) }
	}
	return afiClock{Every: every, Jitter: jitter, Now: o.Now, Logf: o.Logf,
		RouteNow: o.RouteNow}
}

// afiGoogleSources is Gmail and Calendar on the connected Google account,
// or nothing when there is none.
func afiGoogleSources(ctx context.Context, o afiHostOptions) []ab.Source {
	if ctx.Err() != nil {
		return nil
	}
	// The client's token source retains this context for renewals between
	// steps, for as long as this live clock has permission to poll.
	client, account, err := o.Google(ctx)
	if err != nil || client == nil || ctx.Err() != nil {
		return nil
	}
	return []ab.Source{
		&sources.GmailSource{Client: client, Owner: account},
		&sources.CalendarSource{Client: client, Owner: account, Now: o.Now},
	}
}

// Brain is the hosted brain, or false once it is closed.
func (h *afiHost) Brain() (wire.Brain, bool) {
	if h == nil || h.closed.Load() || h.brain == nil {
		return nil, false
	}
	if h.modelNow != nil || h.routeNow != nil || h.setup != nil {
		live := afiLiveStatusBrain{Brain: h.brain, now: h.modelNow, route: h.statusRoute(), setup: h.setup}
		if m, ok := h.brain.(wire.Messages); ok {
			return afiLiveMessagesBrain{afiLiveStatusBrain: live, Messages: m}, true
		}
		return live, true
	}
	return h.brain, true
}

// statusRoute is the route check afi.brain.status reports. While Afi mail
// triage is off nothing polls Google, so an unsafe route is not why the brain
// is quiet and no idle reason is shown: the opt-in stays the first gate.
func (h *afiHost) statusRoute() func() (string, bool) {
	if h.routeNow == nil || h.watching == nil {
		return h.routeNow
	}
	return func() (string, bool) {
		model, safe := h.routeNow()
		return model, safe || !h.watching()
	}
}

// afiLiveStatusBrain is the brain with afi.brain.status naming the model its calls
// resolve to when asked, so a binding changed since start shows at once, and,
// in shadow mode, the setup steps still missing.
type afiLiveStatusBrain struct {
	wire.Brain
	now   func() string
	route func() (string, bool)
	setup func(context.Context) []wire.SetupStep
}

func (l afiLiveStatusBrain) Status(ctx context.Context, scope ab.Scope) (wire.Status, error) {
	s, err := l.Brain.Status(ctx, scope)
	if err != nil {
		return s, err
	}
	if l.route != nil {
		model, safe := l.route()
		if model != "" {
			s.Model = model
		}
		if !safe {
			s.Idle = googleroute.AfiIdle
		}
	} else if l.now != nil {
		if model := l.now(); model != "" {
			s.Model = model
		}
	}
	if l.setup != nil {
		s.Setup = l.setup(ctx)
	}
	return s, nil
}

// Close stops the clock, waiting for a step in hand, and closes the store.
func (h *afiHost) Close() {
	if h == nil {
		return
	}
	h.once.Do(func() {
		h.closed.Store(true)
		h.cancel()
		<-h.done
		h.runClosers()
		_ = h.store.Close()
	})
}

// onClose registers fn to run at Close (AfiDeps.OnClose).
func (h *afiHost) onClose(fn func()) {
	if fn == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closers = append(h.closers, fn)
}

// runClosers runs the registered closers, last first, once.
func (h *afiHost) runClosers() {
	fns := func() []func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		fns := h.closers
		h.closers = nil
		return fns
	}()
	for i := len(fns) - 1; i >= 0; i-- {
		fns[i]()
	}
}

// afiStore is the running brain's store, or nil while the brain is off or
// closed.
func (b *appBackend) afiStore() *store.Store {
	h := b.afi.Load()
	if h == nil || h.closed.Load() {
		return nil
	}
	return h.store
}

// AfiBrain is the brain appwire serves the afi.* methods from.
func (b *appBackend) AfiBrain() (wire.Brain, bool) {
	return b.afi.Load().Brain()
}

// startAfiBrain starts the brain before the protocol says hello, and answers
// what stops it.
func (b *appBackend) startAfiBrain() (stop func()) {
	// The model status names is the one the brain's calls resolve to (the
	// afi role's binding, else the configured default), read from the
	// settings file alone; the Completer resolves the live route, with its
	// price, on every call, off the app's first screen.
	h, err := startAfiHost(afiHostOptions{
		Root:      afiRoot(),
		Google:    b.afiGoogle,
		Orders:    b.orderStore,
		Completer: b.afiCompleterFor(),
		Now:       b.now,
		Loc:       time.Local,
		ModelNow:  afiModelNow,
		RouteNow:  afiRouteNow,
		Setup: func(ctx context.Context) []wire.SetupStep {
			return afiSetupSteps(ctx, b.afiGoogleConnected())
		},
	})
	if err != nil {
		log.Printf("afi brain: off: the store could not open")
		return func() {}
	}
	if h == nil {
		return func() {}
	}
	b.afi.Store(h)
	return h.Close
}

// afiGoogle is the local Google connection's client and address.
func (b *appBackend) afiGoogle(ctx context.Context) (*http.Client, string, error) {
	m, err := b.pluginManager()
	if err != nil {
		return nil, "", err
	}
	client, err := m.Client(ctx, "google")
	if err != nil {
		return nil, "", err
	}
	account := ""
	for _, s := range m.Services() {
		if s.ID == "google" {
			account = s.Account
		}
	}
	return client, account, nil
}

// afiClock steps the runner: once at start, then every Every plus jitter
// after the last step ended, so a slow step delays the next and never
// overlaps it.
type afiClock struct {
	Step     func(ctx context.Context, now time.Time) (wire.StepResult, error)
	Every    time.Duration
	Jitter   func() time.Duration
	Now      func() time.Time
	Logf     func(format string, args ...any)
	RouteNow func() (string, bool)
}

// startAfiClock runs the clock until the answer is called, which waits for
// the step in hand.
func startAfiClock(c afiClock) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	guard.Go("app/afi-clock", func() {
		defer close(done)
		c.run(ctx)
	})
	return func() {
		cancel()
		<-done
	}
}

func (c afiClock) run(ctx context.Context) {
	for ctx.Err() == nil {
		c.step(ctx)
		if ctx.Err() != nil {
			return
		}
		wait := c.Every
		if c.Jitter != nil {
			wait += c.Jitter()
		}
		if !afiSleep(ctx, wait) {
			return
		}
	}
}

func (c afiClock) step(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	if c.RouteNow != nil {
		if _, safe := c.RouteNow(); !safe {
			return
		}
	}
	ctx, cancel := context.WithTimeout(ctx, afiStepWithin)
	defer cancel()
	r, err := c.Step(ctx, c.Now())
	if c.Logf == nil {
		return
	}
	if err != nil {
		c.Logf("afi brain: step failed")
		return
	}
	if r.Signals > 0 || r.Created > 0 || r.Updated > 0 || r.Pings > 0 {
		c.Logf("afi brain: step: %d signals, %d dropped, %d triaged, %d new threads, %d updated, %d home items, %d pings, $%.4f",
			r.Signals, r.Dropped, r.Triaged, r.Created, r.Updated, r.HomeItems, r.Pings, r.SpendUSD)
	}
}
