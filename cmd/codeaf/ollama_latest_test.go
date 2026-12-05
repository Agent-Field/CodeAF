package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/modelsource/sourcestub"
	"github.com/Agent-Field/codeaf/internal/tui3"
)

func TestContract5OllamaShelfKeepsLegacyWindow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEAF_HOME", dir)
	stub := sourcestub.New("flint:latest", "hf.co/user/repo:latest")
	defer stub.Close()
	source := shelfModelSource(t, modelsource.OllamaID)
	outcome, err := config.ConnectService(t.Context(), dir, config.PersistedSource{
		ID: source.ID, Written: "local-runner", Address: stub.URL(),
	}, source, nil)
	if err != nil || !outcome.Listed {
		t.Fatalf("connect = %+v, %v", outcome, err)
	}
	sources := config.ResolveSources(dir, "", "")
	service, ok := sources.ByID(source.ID)
	if !ok {
		t.Fatal("Ollama did not reconnect from the profile")
	}
	options := catalog.Options{Dir: dir}
	shelf := newV3ModelShelf(nil, options)
	shelf.setSources(sources)
	stub.Refuse(503, "listing temporarily unavailable")
	seed := []tui3.Model{{ID: "flint", ContextLength: 32000}, {ID: "hf.co/user/repo"}}
	if _, err := shelf.refreshService(t.Context(), service, seed); err != nil {
		t.Fatal(err)
	}
	reopened := newV3ModelShelf(nil, options)
	reopened.setSources(config.ResolveSources(dir, "", ""))
	rows := reopened.modelsForService(service)
	if len(rows) != 2 || rows[0].ID != "flint" || rows[1].ID != "hf.co/user/repo" {
		t.Fatalf("shelf rows after reopening = %+v", rows)
	}
	if got := reopened.contextWindow("local-runner/flint:latest"); got != 32000 {
		t.Fatalf("context window for the saved spelling = %d", got)
	}
	address, door := serviceCompartmentIdentity(service)
	reopened.stock(source.ID, address, door, append(rows, tui3.Model{ID: "flint:latest", ContextLength: 16000}))
	if got := reopened.contextWindow("local-runner/flint:latest"); got != 16000 {
		t.Fatalf("exact row lost to legacy fallback: context = %d", got)
	}
}
