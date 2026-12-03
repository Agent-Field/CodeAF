package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/redact"
)

// LIVE TRIAGE (layer B without the judge): -live-triage replays a scenario
// with every kept signal triaged on -afi-model, scored by the same oracles
// as the cassette run. The model and its prices come from the flags; the
// key is read from the profile's config by the config loader, inside this
// process, and is never printed, logged or written anywhere.

// errServedModel stops a live run whose answer came from another model.
var errServedModel = errors.New("live triage: the answer was served by another model")

// errLiveCap stops a live run at its spend cap.
var errLiveCap = errors.New("live triage: the run's spend cap is reached")

// LiveTriage builds the live triage completer for -afi-model at rates,
// with the key read from keyProfile's config ("" is the state root's
// profile). It is a seam so the tests run with no key and no network.
var LiveTriage = func(rates triage.Rates, keyProfile string) (triage.Completer, error) {
	key := config.PersistedAPIKey(keyProfile)
	if key == "" {
		return nil, errors.New("live triage: the profile holds no provider key")
	}
	return triage.ProviderCompleter{Config: provider.Config{APIKey: key, BaseURL: config.DefaultBaseURL}, Price: rates}, nil
}

// liveMeter wraps a live completer: reasoning off (as the host's brain
// calls go), the served model checked against the one asked for on every
// answer, one retry of a failed call that confirmed no cost, and a spend cap.
type liveMeter struct {
	inner triage.Completer
	model string
	cap   float64

	mu     sync.Mutex
	calls  int
	failed int
	spent  float64
	served map[string]int
}

func newLiveMeter(inner triage.Completer, model string, capUSD float64) *liveMeter {
	return &liveMeter{inner: inner, model: model, cap: capUSD, served: map[string]int{}}
}

func (l *liveMeter) Rates(ctx context.Context) (triage.Rates, error) { return l.inner.Rates(ctx) }

func (l *liveMeter) Complete(ctx context.Context, req triage.StructuredRequest) ([]byte, triage.Usage, error) {
	ctx = provider.WithRequiredReasoningEffort(ctx, provider.EffortOff)
	for attempt := 0; ; attempt++ {
		l.mu.Lock()
		over := l.cap > 0 && l.spent >= l.cap
		l.mu.Unlock()
		if over {
			return nil, triage.Usage{}, errLiveCap
		}
		raw, u, err := l.inner.Complete(ctx, req)
		l.mu.Lock()
		l.calls++
		l.spent += u.CostUSD
		if m := strings.TrimSpace(u.Model); m != "" {
			l.served[m]++
		}
		if err != nil {
			l.failed++
		}
		l.mu.Unlock()
		if err == nil && strings.TrimSpace(u.Model) != l.model {
			return nil, u, fmt.Errorf("%w: asked %s, served %q", errServedModel, l.model, u.Model)
		}
		if err != nil && u.CostUSD <= 0 && attempt == 0 && ctx.Err() == nil {
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
				continue
			}
		}
		if err != nil {
			err = errors.New(redact.Secrets(err.Error()))
		}
		return raw, u, err
	}
}

// LiveSummary is what a live run spent and which model served it.
type LiveSummary struct {
	Model    string         `json:"model"`
	Calls    int            `json:"calls"`
	Failed   int            `json:"failed"`
	SpendUSD float64        `json:"spendUsd"`
	Served   map[string]int `json:"served"`
}

func (l *liveMeter) summary() LiveSummary {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := LiveSummary{Model: l.model, Calls: l.calls, Failed: l.failed, SpendUSD: l.spent, Served: map[string]int{}}
	for k, v := range l.served {
		s.Served[k] = v
	}
	return s
}

// line is the summary in one line for stdout.
func (s LiveSummary) line() string {
	var ids []string
	for id, n := range s.Served {
		ids = append(ids, fmt.Sprintf("%s×%d", id, n))
	}
	sort.Strings(ids)
	return fmt.Sprintf("live: %d calls (%d failed), US$%.4f, served %s", s.Calls, s.Failed, s.SpendUSD, strings.Join(ids, ", "))
}

func writeLiveSummary(dir string, s LiveSummary) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "live.json"), raw, 0o644)
}
