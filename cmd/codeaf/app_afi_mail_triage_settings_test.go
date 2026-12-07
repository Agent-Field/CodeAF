package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
)

func TestAppAfiMailTriageSwitchOverTheWire(t *testing.T) {
	t.Setenv("CODEAF_AFI_BRAIN", "")
	s := newLocalSetup(t)
	if !strings.Contains(s.hello, `"settings.afi_mail_triage"`) {
		t.Fatalf("hello omits settings.afi_mail_triage: %s", s.hello)
	}
	read := func(method string, params any, want bool, pin string) {
		t.Helper()
		var reply struct {
			Settings struct {
				AfiMailTriage *bool  `json:"afi_mail_triage"`
				PinnedBy      string `json:"afi_mail_triage_pinned_by"`
			} `json:"settings"`
		}
		s.must(method, params, &reply)
		settings := reply.Settings
		if settings.AfiMailTriage == nil || *settings.AfiMailTriage != want || settings.PinnedBy != pin {
			t.Fatalf("%s says %+v, want afi_mail_triage=%v and pin=%q", method, settings, want, pin)
		}
	}
	read("settings.get", struct{}{}, false, "")
	read("settings.set", map[string]bool{"afi_mail_triage": true}, true, "")
	read("settings.get", struct{}{}, true, "")
	read("settings.set", map[string]bool{"afi_mail_triage": false}, false, "")
	for _, bad := range []any{nil, "on", 1} {
		if msg := s.mustFail("settings.set", map[string]any{"afi_mail_triage": bad}, appwire.CodeBadParams); msg != "afi_mail_triage must be true or false" {
			t.Fatalf("refusal for %v = %q", bad, msg)
		}
	}
	t.Setenv("CODEAF_AFI_BRAIN", "yes")
	read("settings.get", struct{}{}, true, "CODEAF_AFI_BRAIN")
	t.Setenv("CODEAF_AFI_BRAIN", "no")
	read("settings.get", struct{}{}, false, "CODEAF_AFI_BRAIN")
	before := config.ToolApprovalModeAt(config.ProfileDir())
	msg := s.mustFail("settings.set", map[string]any{"afi_mail_triage": true, "asks_before": "deny"}, appwire.CodeBadParams)
	if msg != "Afi mail triage is set by CODEAF_AFI_BRAIN" {
		t.Fatalf("pin refusal = %q", msg)
	}
	if config.ToolApprovalModeAt(config.ProfileDir()) != before {
		t.Fatal("a refused patch still changed another field")
	}
	t.Setenv("CODEAF_AFI_BRAIN", "maybe")
	read("settings.get", struct{}{}, false, "")
	read("settings.set", map[string]bool{"afi_mail_triage": true}, true, "")
}

type afiTestTransport func(*http.Request) (*http.Response, error)

func (f afiTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestAppAfiMailTriageSwitchStartsAndCancelsLivePolling(t *testing.T) {
	t.Setenv("CODEAF_AFI_BRAIN", "")
	s := newLocalSetup(t)
	var connected atomic.Bool
	var googleCalls, requests, ticks, steps atomic.Int32
	built := make(chan []ab.Source, 4)
	step := make(chan context.Context, 1)
	pollResult := make(chan error, 1)
	resumeStep := make(chan struct{})
	useAfiFactories(t,
		func(AfiDeps) (wire.Brain, wire.HomeWriter) { return hostBrain{}, nil },
		func(d AfiDeps, _ wire.HomeWriter) (wire.Runner, wire.Meter) {
			built <- d.Sources
			return stepFunc(func(ctx context.Context, _ ab.Scope, _ time.Time) (wire.StepResult, error) {
				if steps.Add(1) != 1 {
					return wire.StepResult{}, nil
				}
				step <- ctx
				select {
				case <-resumeStep:
				case <-time.After(5 * time.Second):
				}
				if len(d.Sources) > 0 {
					_, _, err := d.Sources[0].Poll(ctx, "")
					pollResult <- err
				}
				return wire.StepResult{}, nil
			}), hostMeter{}
		})
	client := &http.Client{Transport: afiTestTransport(func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return nil, errors.New("unexpected Google request")
	})}
	o := afiTestOptions(t, map[string]string{afiShadowEnv: "1"}, func(ctx context.Context) (*http.Client, string, error) {
		googleCalls.Add(1)
		if !connected.Load() {
			return afiNoGoogle(ctx)
		}
		return client, "", nil
	})
	o.Watching = config.AfiMailTriageOn
	o.Every = 10 * time.Millisecond
	o.Jitter = func() time.Duration { ticks.Add(1); return 0 }
	h, err := startAfiHost(o)
	if err != nil || h == nil {
		t.Fatalf("host %v err %v", h, err)
	}
	t.Cleanup(h.Close)
	released := false
	defer func() {
		if !released {
			close(resumeStep)
		}
	}()
	s.backend.afi.Store(h)
	fact, err := h.store.AddFact(context.Background(), ab.ScopePersonal, store.MemoryInput{
		Subject: "desk", Predicate: "color", Value: "blue", Origin: ab.OriginUser,
	})
	if err != nil {
		t.Fatal(err)
	}
	readSources := func(want int) {
		t.Helper()
		select {
		case got := <-built:
			if len(got) != want || (want == 2 && (got[0].Name() != ab.SourceGmail || got[1].Name() != ab.SourceCalendar)) {
				t.Fatalf("runner received %v, want %d sources", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("the runner was not built")
		}
	}
	readSources(0)
	if googleCalls.Load() != 0 || ticks.Load() != 0 || len(step) != 0 {
		t.Fatal("shadow mode looked for Google or started a clock without opt-in")
	}
	s.must("settings.set", map[string]bool{"afi_mail_triage": true}, nil)
	afiWaitFor(t, func() bool { return googleCalls.Load() > 0 && ticks.Load() > 0 })
	if !config.AfiMailTriageOn() || len(built) != 0 || len(step) != 0 {
		t.Fatal("enabling before Google connected did not save the choice or wait for sources")
	}
	connected.Store(true)
	readSources(2)
	var stepCtx context.Context
	select {
	case stepCtx = <-step:
	case <-time.After(2 * time.Second):
		t.Fatal("the clock did not step after Google connected")
	}
	s.must("settings.set", map[string]bool{"afi_mail_triage": false}, nil)
	if !errors.Is(stepCtx.Err(), context.Canceled) || len(pollResult) != 0 {
		t.Fatalf("off should cancel a step without waiting for it, context %v, completed %d", stepCtx.Err(), len(pollResult))
	}
	close(resumeStep)
	released = true
	readSources(0)
	if err := <-pollResult; !errors.Is(err, context.Canceled) || requests.Load() != 0 {
		t.Fatalf("after off, source poll returned %v and made %d requests", err, requests.Load())
	}
	kept, err := h.store.FactByID(context.Background(), ab.ScopePersonal, fact.ID)
	if err != nil || kept.Value != fact.Value {
		t.Fatalf("after off, saved memory = %+v, %v", kept, err)
	}
	lookups, clockTicks := googleCalls.Load(), ticks.Load()
	h.Close()
	if steps.Load() != 1 || googleCalls.Load() != lookups || ticks.Load() != clockTicks || config.AfiMailTriageOn() {
		t.Fatal("polling continued after the switch was turned off")
	}
}
