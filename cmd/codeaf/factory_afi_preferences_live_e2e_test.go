//go:build e2e

package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
)

func TestLiveAfiReplyPreferences(t *testing.T) {
	if os.Getenv(liveFactoryOptIn) != "1" || liveFactoryKey == "" {
		t.Skip("requires the live factory opt-in and a configured OpenRouter key")
	}
	const model = "deepseek/deepseek-v4.1-flash-1017"
	recorder := newLiveRecorderForModel(t, config.DefaultBaseURL, model)
	recorder.maxCalls = 6
	base := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = recorder.server.URL
	t.Cleanup(func() { factoryWorkstreamAgentBase = base })

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	run := factoryWorkstreamAgent(nil, func() (config.Config, error) {
		return config.Config{Model: model}, nil
	})
	var reply string
	_, err := run(ctx, serve.AgentTurn{
		Workstream: "ws_test", Name: "Release notes", Asker: "test", Turn: "turn_test", Now: time.Now(),
		Text: "Brief me in a single sentence. The release checklist is ready for review.",
		Key:  liveFactoryKey, Dir: t.TempDir(), Door: &agentTestDoor{},
		Preferences: api.AfiPreferencesSet{Tone: "warm", BriefLength: "short"},
		Step: func(kind, text, _ string, _ bool) {
			if kind == api.AgentEntryAgent {
				reply = text
			}
		},
	})
	// Report model identifiers without logging prompts, replies or credentials.
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	t.Logf("requested models %v, served models %v, HTTP statuses %v", recorder.requests, recorder.replies, recorder.statuses)
	if err != nil || reply == "" || !strings.Contains(strings.ToLower(reply), "review") {
		t.Fatalf("Afi reply smoke check failed (runner error: %t, usable reply: %t)", err != nil, reply != "")
	}
	if recorder.calls == 0 || recorder.requests[model] != recorder.calls ||
		len(recorder.replies) != 1 || recorder.replies[model] == 0 || len(recorder.problems) != 0 {
		t.Fatal("model pin check failed")
	}
}
