//go:build e2e

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestLiveOrganizeQuotesBeforeOneApprovedModelRequest(t *testing.T) {
	if os.Getenv(liveFactoryOptIn) != "1" {
		t.Skip("opt in to the priced OpenRouter check")
	}
	if liveFactoryKey == "" {
		t.Fatal("no configured OpenRouter credential")
	}
	const model = "deepseek/deepseek-v4.1-flash-1017"
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cat, err := catalog.Refresh(ctx, catalog.Options{
		BaseURL: config.DefaultBaseURL, APIKey: liveFactoryKey, Dir: t.TempDir(), NoDedicatedMedia: true,
	})
	if err != nil {
		t.Fatal("OpenRouter catalog could not be read")
	}
	defer cat.Close()
	previous := config.CrewCatalog
	config.CrewCatalog = cat.ModelsNow
	t.Cleanup(func() { config.CrewCatalog = previous })

	recorder := newLiveRecorderForModel(t, config.DefaultBaseURL, model)
	dir := t.TempDir()
	t.Setenv(home.EnvVar, dir)
	proposer, err := session.NewTeamProposer(session.TeamProposerConfig{
		Model: model, APIKey: liveFactoryKey, BaseURL: recorder.server.URL, ProfileDir: dir,
	})
	if err != nil {
		t.Fatal("the naming proposer could not be opened")
	}
	b := &appBackend{
		profileDir: dir, now: time.Now, state: &appState{path: filepath.Join(dir, "app.json")},
		agents: map[string]*appAgent{}, organizeProposer: proposer,
	}
	for id, title := range map[string]string{"a": "Plan the CSV export", "b": "Review CSV column names"} {
		b.agents[id] = &appAgent{view: appwire.Agent{ID: id, Title: title, Workspace: filepath.Join(dir, id), State: appwire.StateIdle}, opening: true, users: 1}
	}
	quoted, err := b.CrewsOrganize(ctx, appwire.OrganizeAsk{Pass: "model"})
	if err != nil || quoted.Estimate == nil || quoted.Estimate.Model != model || quoted.Estimate.USD <= 0 {
		t.Fatalf("Organize estimate = %+v, error = %v", quoted, err)
	}
	recorder.mu.Lock()
	before := recorder.calls
	recorder.mu.Unlock()
	if before != 0 {
		t.Fatalf("request before explicit approval: %d", before)
	}
	approved := appwire.OrganizeAsk{Pass: "model", Approval: quoted.Estimate.Approval}
	receipt, err := b.CrewsOrganize(ctx, approved)
	if err != nil || receipt.Model != model || receipt.CostUSD == nil {
		t.Fatalf("approved Organize = %+v, error = %v", receipt, err)
	}
	if _, err := b.CrewsOrganize(ctx, approved); appwireCode(err) != appwire.CodeConflict {
		t.Fatalf("reused approval = %v", err)
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.calls != 1 || recorder.requests[model] != 1 || recorder.replies[model] == 0 ||
		recorder.cost <= 0 || len(recorder.problems) > 0 {
		t.Fatalf("calls = %d, cost = %g, statuses = %v, problems = %v", recorder.calls, recorder.cost, recorder.statuses, recorder.problems)
	}
	t.Logf("quoted %.6f USD, then charged %.6f USD for one %s request", quoted.Estimate.USD, recorder.cost, model)
}
