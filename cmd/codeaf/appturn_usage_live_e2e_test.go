//go:build e2e

package main

import (
	"os"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestLiveTurnDoneReportsOpenRouterUsage(t *testing.T) {
	if os.Getenv("CODEAF_LIVE_TURN_USAGE") != "1" {
		t.Skip("set CODEAF_LIVE_TURN_USAGE=1 to verify with OpenRouter")
	}
	if liveFactoryKey == "" {
		t.Fatal("configured OpenRouter key is unavailable")
	}
	recorder := newLiveRecorder(t, config.DefaultBaseURL)
	recorder.maxCalls = 4
	d := newUnreadDisk(t)
	profile := t.TempDir()
	d.backend.open = func(ask appOpenAsk) (*appConn, error) {
		agent, err := session.New(session.Config{
			Workspace: ask.Workspace, Place: session.Place{Dir: d.dir}, SessionFile: ask.Transcript,
			ProfileDir: profile, Model: liveFactoryModel, APIKey: liveFactoryKey, BaseURL: recorder.server.URL,
			OneModel: true, Routing: provider.RoutingOff, DeterministicNames: true,
		})
		if err != nil {
			return nil, err
		}
		return &appConn{Conv: agent, Workspace: ask.Workspace, Transcript: ask.Transcript, Release: func() { _ = agent.Close() }}, nil
	}
	d.listed()
	if _, err := d.backend.OpenAgent(d.id); err != nil {
		t.Fatal("could not open the live conversation")
	}
	turn, err := d.backend.Send(d.id, "Reply with the word PAPAYA. No tools.", "")
	if err != nil {
		t.Fatal("could not start the live conversation")
	}
	index := d.rec.waitFor(t, 90*time.Second, appTurnDone)
	d.rec.mu.Lock()
	done := d.rec.data[index].(appwire.TurnDone)
	d.rec.mu.Unlock()
	if done.Turn != turn || !done.OK || done.Usage == nil || done.Usage.Input <= 0 || done.Usage.Output <= 0 || done.Usage.CostUSD <= 0 {
		recorder.mu.Lock()
		defer recorder.mu.Unlock()
		t.Fatalf("missing live metered usage: ok=%v, http=%v, error kind=%q, provider status=%d", done.OK, recorder.statuses, done.ErrorKind, done.Status)
	}
	assertLiveRecorder(t, recorder)
}
