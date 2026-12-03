package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/agentjob"
	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	_ "github.com/Agent-Field/codeaf/internal/afibrain/kinds" // the built-in kinds join afibrain.Default
	afirun "github.com/Agent-Field/codeaf/internal/afibrain/run"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/session"
)

// THE INTEGRATOR FILLS THE HOST'S FACTORY SEAM (afibrain_host.go): the
// facade (internal/afibrain/brain), the runner (internal/afibrain/run) and
// agent channels (internal/afibrain/agentjob), all on the host's store.
//
// THE SPEND LAW. Every model call the brain makes goes through the host's
// quoted Completer (afibrain_completer.go): the facade's replies directly,
// and triage through afiTriage, which adapts it. Replay answers triage from
// the cassette or the fixture's recorded answers and never calls a model,
// unless it is a live replay (AfiDeps.ReplayLive), which triages through
// afiTriage like the live sources.
//
// SHADOW MODE (AfiDeps.Shadow): the runner's Ping only records a
// would-have-pinged row (afirun.WouldPing; the day and the thread id, never the
// words), agent channels are not built, and the first step of each new day
// appends the finished day's counts to shadow.log (0600). The sources only
// read (internal/afibrain/sources: GETs of read-only lists and gets), and
// nothing here sends mail or writes to Gmail or Calendar. There is no Actor
// seam at all: the brain acts on nothing outside its own store.
func init() {
	newAfiBrain = wireAfiBrain
	newAfiRunner = wireAfiRunner
	newAfiAgents = wireAfiAgents
}

// wireAfiBrain builds the facade; it is also the runner's HomeWriter.
func wireAfiBrain(d AfiDeps) (wire.Brain, wire.HomeWriter) {
	b := brain.New(brain.Deps{Store: d.Store, Agents: d.Agents, Completer: d.Completer, Now: d.Now, Loc: d.Loc, Model: d.Model, Replay: d.Replay})
	return b, b
}

// wireAfiRunner builds the runner on the brain's store, with live sources
// or the replay's, and binds it to the brain as its Meter.
func wireAfiRunner(d AfiDeps, hw wire.HomeWriter) (wire.Runner, wire.Meter) {
	deps := afirun.Deps{Store: d.Store, Topics: topics.New(d.Store), Registry: ab.Default, Sources: d.Sources,
		Home: hw, Now: d.Now, Loc: d.Loc, CapUSD: d.CapUSD}
	if d.Completer != nil {
		deps.Completer = afiTriage{c: d.Completer}
	}
	var users, lines []afirun.Line // the fixture's scripted acts, and all its lines, in replay
	if d.ReplayPath != "" {
		clock := d.Now
		if clock == nil {
			clock = time.Now
		}
		// The recorded answers are booked at the host route's price when it
		// has one, so a replay's spend reads like the real brain's would.
		rates := triage.Recorded()
		if p, ok := d.Completer.(afiPricer); ok {
			if r, err := p.triageRates(context.Background()); err == nil {
				rates = r
			}
		}
		rp, err := afirun.OpenReplay(d.Store, d.ReplayPath, d.CassettePath, clock, rates)
		if err != nil {
			log.Printf("afi brain: replay: the fixture could not be read")
			return nil, nil
		}
		if d.OnClose != nil {
			d.OnClose(rp.Close) // the cassette stays open while the runner steps
		}
		deps.Sources = rp.Sources
		lines = rp.Lines
		for _, l := range rp.Lines {
			if l.T == afirun.LineUser {
				users = append(users, l)
			}
		}
		// A live replay triages through the host's model, raw: keyMatch
		// only translates recorded keys, and a live model sees real ids.
		// The cassette is not read then.
		if d.ReplayLive && deps.Completer == nil {
			log.Printf("afi brain: replay: live triage asked for, but no model is configured; using the recorded answers")
		}
		if !d.ReplayLive || deps.Completer == nil {
			deps.Completer = rp.Completer
		}
	}
	if deps.Completer == nil {
		return nil, nil // nothing can triage; the brain still answers reads
	}
	if d.Shadow {
		deps.Ping = afirun.WouldPing(d.Store, d.Loc)
	}
	r := afirun.New(deps)
	b, _ := hw.(*brain.Brain)
	if b != nil {
		b.SetMeter(r)
	}
	// Shadow mode is for the real sources: a replay with scripted acts
	// plays them and writes no shadow.log, even with CODEAF_AFI_SHADOW=1.
	if len(users) > 0 && b != nil {
		return &afiReplayActs{Runner: r, st: d.Store, b: b, lines: lines, users: users}, r
	}
	if d.Shadow && d.Root != "" {
		return &afiShadowRunner{Runner: r, path: filepath.Join(d.Root, afiShadowLog), loc: d.Loc}, r
	}
	return r, r
}

// wireAfiAgents builds agent channels on the backend's Automation store and
// records each finished run into its channel. Off in shadow mode and
// without an order store.
func wireAfiAgents(d AfiDeps) wire.AgentJobs {
	if d.Shadow || d.Orders == nil {
		return nil
	}
	jobs := agentjob.New(agentjob.Deps{Store: d.Store, Automations: d.Orders, Completer: d.Completer, Connected: d.Connected,
		Now: d.Now, Workspace: home.Dir(), Zone: session.LocalZone()})
	// Close unsubscribes, then waits for runs already being recorded, so
	// none reaches the store after it closes.
	var (
		mu       sync.Mutex
		inFlight sync.WaitGroup
		closed   bool
	)
	stop := automation.OnRunDone(func(r automation.Run) {
		mu.Lock()
		defer mu.Unlock()
		if closed {
			return
		}
		inFlight.Add(1)
		guard.Go("app/afi-agent-run", func() {
			defer inFlight.Done()
			_, _ = jobs.OnRun(context.Background(), r)
		})
	})
	if d.OnClose != nil {
		d.OnClose(func() {
			stop()
			func() {
				mu.Lock()
				defer mu.Unlock()
				closed = true
			}()
			inFlight.Wait()
		})
	}
	return jobs
}

// afiTriage adapts the host's quoted Completer to triage's. Its rates are
// the host route's (afiPricer), read before every call; a completer that
// cannot say its price is refused by triage, never estimated as free.
type afiTriage struct{ c wire.Completer }

// afiPricer is a host completer that can say where its next call goes and
// what it costs there.
type afiPricer interface {
	triageRates(ctx context.Context) (triage.Rates, error)
}

func (a afiTriage) Rates(ctx context.Context) (triage.Rates, error) {
	p, ok := a.c.(afiPricer)
	if !ok {
		return triage.Rates{}, triage.ErrUnpriced
	}
	return p.triageRates(ctx)
}

func (a afiTriage) Complete(ctx context.Context, req triage.StructuredRequest) ([]byte, triage.Usage, error) {
	text, cost, err := a.c.Text(ctx, wire.TextRequest{Key: req.Key, System: req.System, User: req.User, Schema: req.Schema, MaxTokens: req.MaxTokens})
	return []byte(text), triage.Usage{CostUSD: cost}, err
}

// afiReplayActs plays the replay fixture's user lines (answers, dismissals,
// a channel accepted) through the brain before the first step at or after
// each line's time, as run.RunReplay does between its steps.
type afiReplayActs struct {
	*afirun.Runner
	st    *store.Store
	b     *brain.Brain
	lines []afirun.Line // the whole fixture: an act finds its thread through its case's signals
	users []afirun.Line // in fixture order; played ones are dropped

	mu sync.Mutex
}

func (a *afiReplayActs) Step(ctx context.Context, scope ab.Scope, now time.Time) (wire.StepResult, error) {
	a.playDue(ctx, now)
	return a.Runner.Step(ctx, scope, now)
}

// playDue plays the scripted acts due by now, in order.
func (a *afiReplayActs) playDue(ctx context.Context, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for len(a.users) > 0 && !a.users[0].At.After(now) {
		if err := afirun.PlayUser(ctx, a.st, a.b, a.lines, a.users[0]); errors.Is(err, afirun.ErrActUnplayed) {
			log.Printf("afi brain: replay: a scripted act found nothing to act on")
		} else if err != nil {
			log.Printf("afi brain: replay: a scripted act could not be played")
		}
		a.users = a.users[1:]
	}
}

// afiShadowRunner writes the finished day's counts on the first step of a
// new day: one line per day, never content.
type afiShadowRunner struct {
	*afirun.Runner
	path string
	loc  *time.Location

	mu     sync.Mutex
	logged string // the last day written ("" until read from the file)
	read   bool
}

func (s *afiShadowRunner) Step(ctx context.Context, scope ab.Scope, now time.Time) (wire.StepResult, error) {
	s.logDay(ctx, scope, now)
	return s.Runner.Step(ctx, scope, now)
}

// logDay writes the finished day's line on the first step of a new day,
// before that step changes anything, so the line holds that day's state.
func (s *afiShadowRunner) logDay(ctx context.Context, scope ab.Scope, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.read {
		s.logged, s.read = lastShadowDay(s.path), true
	}
	loc := s.loc
	if loc == nil {
		loc = time.Local
	}
	local := now.In(loc)
	dayEnd := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc).Add(-time.Nanosecond)
	yesterday := dayEnd.Format("2006-01-02")
	switch {
	case s.logged != "" && yesterday <= s.logged:
		return
	case s.logged == "":
		// A fresh log starts with the first day the brain ran in shadow:
		// today's line is written tomorrow.
		s.logged = yesterday
		return
	}
	sum, err := s.DailySummary(ctx, scope, dayEnd)
	if err != nil {
		return // retried on the next step
	}
	if err := afirun.AppendShadowLog(s.path, sum); err != nil {
		log.Printf("afi brain: shadow: the day's line could not be written")
		return
	}
	s.logged = yesterday
}

// lastShadowDay is the day of shadow.log's last line, or "".
func lastShadowDay(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	day, _, _ := strings.Cut(lines[len(lines)-1], " ")
	return day
}
