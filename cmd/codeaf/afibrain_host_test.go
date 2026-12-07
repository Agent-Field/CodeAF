package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// ---- the Completer ----

func afiTestRoute(context.Context) (afiRoute, error) {
	return afiRoute{
		Client: provider.Config{Model: "deepseek/deepseek-v4.1-flash", SourceID: modelsource.DefaultID, BaseURL: "https://openrouter.ai/api/v1"},
		Rates:  catalog.TextRates{Input: 0.051e-6, Output: 0.48e-6},
	}, nil
}

func afiReply(model, text string, cost *float64) *ai.Response {
	return &ai.Response{Model: model, Choices: []ai.Choice{{Message: ai.Message{Role: "assistant", Content: []ai.ContentPart{{Type: "text", Text: text}}}}},
		Usage: &ai.Usage{PromptTokens: 10, CompletionTokens: 5, Cost: cost}}
}

// A BRAIN MODEL CALL IS PRICED, AND THE PRICE CLEARED AGAINST THE DAILY
// LIMIT, BEFORE ANYTHING IS SENT; it is sent under a strict quote on the
// route's own model, and the cost it reports is the provider's confirmed one.
func TestAfiCompleterPricesBeforeItSpends(t *testing.T) {
	var order []string
	var asked float64
	var quoted *provider.QuoteBudget
	charged := 0.00021
	c := &afiCompleter{
		route: afiTestRoute,
		room: func(usd float64) error {
			order = append(order, "room")
			asked = usd
			return nil
		},
		send: func(_ context.Context, r afiRoute, q *provider.QuoteBudget, msgs []ai.Message, maxTokens int, format *ai.ResponseFormat) (*ai.Response, error) {
			order = append(order, "send")
			quoted = q
			if maxTokens != 300 || len(msgs) != 2 || format == nil {
				t.Errorf("sent %d messages, %d tokens, format %v", len(msgs), maxTokens, format)
			}
			return afiReply(r.Client.Model, `{"ok":true}`, &charged), nil
		},
	}
	text, cost, err := c.Text(context.Background(), wire.TextRequest{System: "be brief", User: "what is new", Schema: []byte(`{"type":"object"}`), MaxTokens: 300})
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != "room" || order[1] != "send" {
		t.Fatalf("order %v, want room then send", order)
	}
	// 300 output tokens at $0.48/M alone is $0.000144.
	if asked < 0.000144 || asked > 0.01 {
		t.Fatalf("priced at %v", asked)
	}
	if quoted == nil || !quoted.StrictLimit || quoted.USD != asked || quoted.Model != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("quote %+v, priced %v", quoted, asked)
	}
	if text != `{"ok":true}` || cost != charged {
		t.Fatalf("got %q at %v", text, cost)
	}
}

// A CALL THE DAILY LIMIT CANNOT COVER IS NEVER SENT.
func TestAfiCompleterRefusesWhatTheLimitCannotCover(t *testing.T) {
	sent := false
	c := &afiCompleter{
		route: afiTestRoute,
		room:  func(float64) error { return errors.New("over the daily limit") },
		send: func(context.Context, afiRoute, *provider.QuoteBudget, []ai.Message, int, *ai.ResponseFormat) (*ai.Response, error) {
			sent = true
			return nil, nil
		},
	}
	if _, cost, err := c.Text(context.Background(), wire.TextRequest{System: "s", User: "u", MaxTokens: 100}); err == nil || cost != 0 || sent {
		t.Fatalf("err %v cost %v sent %v", err, cost, sent)
	}
	// A request with no output bound is refused before it is priced.
	c.room = func(float64) error { t.Fatal("priced a request with no bound"); return nil }
	if _, _, err := c.Text(context.Background(), wire.TextRequest{System: "s", User: "u"}); err == nil {
		t.Fatal("no output bound was accepted")
	}
}

// A REPLY WITHOUT A CONFIRMED COST IS AN ERROR, charged at its quote.
func TestAfiCompleterNeedsAConfirmedCost(t *testing.T) {
	c := &afiCompleter{
		route: afiTestRoute,
		room:  func(float64) error { return nil },
		send: func(_ context.Context, r afiRoute, _ *provider.QuoteBudget, _ []ai.Message, _ int, _ *ai.ResponseFormat) (*ai.Response, error) {
			return afiReply(r.Client.Model, "hi", nil), nil
		},
	}
	if _, cost, err := c.Text(context.Background(), wire.TextRequest{System: "s", User: "u", MaxTokens: 100}); err == nil || cost <= 0 {
		t.Fatalf("err %v cost %v", err, cost)
	}
}

// ---- the host ----

type hostBrain struct{ wire.Brain }

type hostRunner struct {
	steps atomic.Int32
}

func (r *hostRunner) Step(context.Context, ab.Scope, time.Time) (wire.StepResult, error) {
	r.steps.Add(1)
	return wire.StepResult{}, nil
}
func (r *hostRunner) Backfill(context.Context, ab.Scope, string, int, time.Time) (wire.Backfill, error) {
	return wire.Backfill{}, nil
}

type hostMeter struct{}

func (hostMeter) SpentToday(context.Context, ab.Scope, time.Time) (float64, error) { return 0, nil }
func (hostMeter) CapUSD() float64                                                  { return 0.5 }
func (hostMeter) PingsToday(context.Context, ab.Scope, time.Time) (int, error)     { return 0, nil }
func (hostMeter) LastBackfill(context.Context, ab.Scope) (*wire.Backfill, error)   { return nil, nil }

// useAfiFactories installs factories for one test and puts the old ones back.
func useAfiFactories(t *testing.T, brain func(AfiDeps) (wire.Brain, wire.HomeWriter), runner func(AfiDeps, wire.HomeWriter) (wire.Runner, wire.Meter)) {
	t.Helper()
	oldBrain, oldRunner := newAfiBrain, newAfiRunner
	newAfiBrain, newAfiRunner = brain, runner
	t.Cleanup(func() { newAfiBrain, newAfiRunner = oldBrain, oldRunner })
}

func afiTestOptions(t *testing.T, env map[string]string, google func(context.Context) (*http.Client, string, error)) afiHostOptions {
	return afiHostOptions{
		Root:     filepath.Join(t.TempDir(), "afibrain"),
		Getenv:   func(k string) string { return env[k] },
		Watching: func() bool { return false },
		Google:   google,
		Now:      func() time.Time { return time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC) },
		Loc:      time.UTC,
		Model:    "deepseek/deepseek-v4.1-flash",
		Every:    time.Hour,
	}
}

func afiNoGoogle(context.Context) (*http.Client, string, error) {
	return nil, "", errors.New("google is not connected")
}

// WITHOUT A FACTORY, OR TURNED OFF, THERE IS NO BRAIN: nothing is opened and
// the engine does not offer afi.topics.
func TestAfiHostIsOffWithoutAFactoryOrWhenTurnedOff(t *testing.T) {
	useAfiFactories(t, nil, nil)
	o := afiTestOptions(t, nil, afiNoGoogle)
	h, err := startAfiHost(o)
	if err != nil || h != nil {
		t.Fatalf("host %v err %v without a factory", h, err)
	}
	if _, err := os.Stat(o.Root); !os.IsNotExist(err) {
		t.Fatalf("a store was opened for a brain that is off: %v", err)
	}
	called := false
	useAfiFactories(t, func(AfiDeps) (wire.Brain, wire.HomeWriter) { called = true; return hostBrain{}, nil }, nil)
	for _, off := range []string{"0", "off", "false", "no"} {
		o := afiTestOptions(t, map[string]string{config.AfiMailTriageEnv: off}, afiNoGoogle)
		o.Watching = func() bool { return true }
		h, err := startAfiHost(o)
		if err != nil || h != nil || called {
			t.Fatalf("%s=%s: host %v err %v called %v", config.AfiMailTriageEnv, off, h, err, called)
		}
	}
	var b appBackend
	if _, on := b.AfiBrain(); on {
		t.Fatal("a backend with no host reports a brain")
	}
}

// WITH A FACTORY THE HOST OPENS A PRIVATE STORE, BUILDS THE BRAIN ON IT, AND
// REPORTS IT. By default, the host stays idle even with Google available.
func TestAfiHostOpensAPrivateStoreAndHostsTheBrain(t *testing.T) {
	t.Setenv("CODEAF_HOME", t.TempDir())
	t.Setenv("CODEAF_AFI_BRAIN", "")
	var got AfiDeps
	var googleCalls, clocks atomic.Int32
	var sourceCount atomic.Int32
	var builds atomic.Int32
	runner := &hostRunner{}
	useAfiFactories(t,
		func(d AfiDeps) (wire.Brain, wire.HomeWriter) { got = d; return hostBrain{}, nil },
		func(d AfiDeps, _ wire.HomeWriter) (wire.Runner, wire.Meter) {
			sourceCount.Add(int32(len(d.Sources)))
			builds.Add(1)
			return runner, hostMeter{}
		})
	o := afiTestOptions(t, nil, func(context.Context) (*http.Client, string, error) {
		googleCalls.Add(1)
		return &http.Client{}, "", nil
	})
	o.Watching = nil
	o.Jitter = func() time.Duration { clocks.Add(1); return 0 }
	h, err := startAfiHost(o)
	if err != nil || h == nil {
		t.Fatalf("host %v err %v", h, err)
	}
	t.Cleanup(h.Close)
	if got.Store == nil || got.CapUSD != afiCapUSD || got.Model != o.Model || got.Now == nil || got.Loc == nil || len(got.Sources) != 0 {
		t.Fatalf("deps %+v", got)
	}
	info, err := os.Stat(filepath.Join(o.Root, store.DatabaseName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("store file: %v %v", info, err)
	}
	b := &appBackend{}
	b.afi.Store(h)
	if brain, on := b.AfiBrain(); !on || brain == nil {
		t.Fatal("the backend does not report its brain")
	}
	time.Sleep(20 * time.Millisecond)
	h.Close()
	if n := runner.steps.Load(); n != 0 {
		t.Fatalf("a clock ran %d steps with no source", n)
	}
	if builds.Load() != 1 || sourceCount.Load() != 0 || googleCalls.Load() != 0 || clocks.Load() != 0 {
		t.Fatalf("off built %d runners, %d sources, called Google %d times, and advanced the clock %d times", builds.Load(), sourceCount.Load(), googleCalls.Load(), clocks.Load())
	}
	if _, on := b.AfiBrain(); on {
		t.Fatal("a closed host still reports its brain")
	}
}

// A CONNECTED GOOGLE ACCOUNT GIVES THE RUNNER MAIL AND CALENDAR, AND STARTS
// THE CLOCK, WHICH STEPS ONCE AT ONCE.
func TestAfiHostBuildsGoogleSourcesAndStartsTheClock(t *testing.T) {
	var got AfiDeps
	runner := &hostRunner{}
	useAfiFactories(t,
		func(AfiDeps) (wire.Brain, wire.HomeWriter) { return hostBrain{}, nil },
		func(d AfiDeps, _ wire.HomeWriter) (wire.Runner, wire.Meter) { got = d; return runner, hostMeter{} })
	o := afiTestOptions(t, nil, func(context.Context) (*http.Client, string, error) {
		return &http.Client{}, "", nil
	})
	o.Watching = func() bool { return true }
	h, err := startAfiHost(o)
	if err != nil || h == nil {
		t.Fatalf("host %v err %v", h, err)
	}
	defer h.Close()
	afiWaitFor(t, func() bool { return runner.steps.Load() == 1 })
	if len(got.Sources) != 2 || got.Sources[0].Name() != ab.SourceGmail || got.Sources[1].Name() != ab.SourceCalendar {
		t.Fatalf("sources %v", got.Sources)
	}
	afiWaitFor(t, func() bool { return runner.steps.Load() == 1 })
}

func TestAfiHostEnvironmentOnOverridesTheWatchingSetting(t *testing.T) {
	for _, on := range []string{"1", "on", "true", "yes"} {
		t.Run(on, func(t *testing.T) {
			runner := &hostRunner{}
			useAfiFactories(t,
				func(AfiDeps) (wire.Brain, wire.HomeWriter) { return hostBrain{}, nil },
				func(d AfiDeps, _ wire.HomeWriter) (wire.Runner, wire.Meter) {
					if len(d.Sources) == 0 {
						return &hostRunner{}, hostMeter{}
					}
					return runner, hostMeter{}
				})
			o := afiTestOptions(t, map[string]string{config.AfiMailTriageEnv: on}, func(context.Context) (*http.Client, string, error) {
				return &http.Client{}, "", nil
			})
			h, err := startAfiHost(o)
			if err != nil || h == nil {
				t.Fatalf("host %v err %v", h, err)
			}
			t.Cleanup(h.Close)
			afiWaitFor(t, func() bool { return runner.steps.Load() == 1 })
		})
	}
}

// REPLAY HANDS THE RUNNER ITS FILES INSTEAD OF LIVE SOURCES, AND RUNS THE
// CLOCK WITHOUT ASKING GOOGLE.
func TestAfiHostReplayHandsTheRunnerItsFiles(t *testing.T) {
	var got AfiDeps
	runner := &hostRunner{}
	useAfiFactories(t,
		func(AfiDeps) (wire.Brain, wire.HomeWriter) { return hostBrain{}, nil },
		func(d AfiDeps, _ wire.HomeWriter) (wire.Runner, wire.Meter) { got = d; return runner, hostMeter{} })
	env := map[string]string{afiReplayEnv: "/fixtures/dot-week.jsonl", afiCassetteEnv: "/fixtures/dot-week.cassette"}
	h, err := startAfiHost(afiTestOptions(t, env, func(context.Context) (*http.Client, string, error) {
		t.Fatal("replay asked Google")
		return nil, "", nil
	}))
	if err != nil || h == nil {
		t.Fatalf("host %v err %v", h, err)
	}
	defer h.Close()
	afiWaitFor(t, func() bool { return runner.steps.Load() >= 1 })
	if got.ReplayPath != "/fixtures/dot-week.jsonl" || got.CassettePath != "/fixtures/dot-week.cassette" || len(got.Sources) != 0 {
		t.Fatalf("deps %+v", got)
	}
	afiWaitFor(t, func() bool { return runner.steps.Load() >= 1 })
}

func afiWaitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// ---- the clock ----

// THE CLOCK KEEPS ONE STEP IN FLIGHT: a step slower than the interval delays
// the next, never overlaps it, and stopping waits for the step in hand.
func TestAfiClockNeverOverlapsSteps(t *testing.T) {
	var mu sync.Mutex
	inFlight, most, steps := 0, 0, 0
	step := func(ctx context.Context, now time.Time) (wire.StepResult, error) {
		mu.Lock()
		inFlight++
		steps++
		most = max(most, inFlight)
		mu.Unlock()
		select {
		case <-time.After(15 * time.Millisecond):
		case <-ctx.Done():
		}
		mu.Lock()
		inFlight--
		mu.Unlock()
		return wire.StepResult{Signals: 1}, nil
	}
	stop := startAfiClock(afiClock{Step: step, Every: time.Millisecond, Jitter: func() time.Duration { return 0 }, Now: time.Now})
	afiWaitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return steps >= 4 })
	stop()
	mu.Lock()
	after, peak, flying := steps, most, inFlight
	mu.Unlock()
	if peak != 1 || flying != 0 {
		t.Fatalf("peak %d in flight, %d still running after stop", peak, flying)
	}
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if steps != after {
		t.Fatalf("stepped %d times after stop", steps-after)
	}
}
