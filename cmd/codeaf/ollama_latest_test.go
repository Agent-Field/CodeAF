package main

import (
	"os"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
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

// THE APP'S MODEL LIST MARKS A DEFAULT SAVED UNDER THE OLD SPELLING on the row
// that replaced it, and offers no second row spelled the old way.
func TestContract5AppModelsListMarksALegacyOllamaDefaultOnItsRow(t *testing.T) {
	root := resolvedTempDir(t)
	_, _ = wakeEnvironment(t, root)
	restore := config.UseAppCredentials(config.NewAppCredentials())
	defer restore()
	settings, err := config.LoadKeyless()
	if err != nil {
		t.Fatal(err)
	}
	stub := sourcestub.New("flint:latest", "qwen3:8b")
	defer stub.Close()
	backend := newAppBackend(newAppRecorder(), nil)
	defer backend.Close()
	if _, err := backend.ListModels(); err != nil {
		t.Fatal(err)
	}
	if err := backend.SetProvider(appwire.KeyParams{Provider: "ollama", Connection: &appwire.Connection{Address: stub.URL()}}); err != nil {
		t.Fatal(err)
	}
	const legacy = "ollama/flint:latest"
	if err := os.WriteFile(config.BudgetConfigPath(settings.ProfileDir), []byte(`{"model.talk":"`+legacy+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		models, err := backend.ListModels()
		if err != nil {
			t.Fatal(err)
		}
		byID := map[string]appwire.Model{}
		for _, model := range models {
			byID[model.ID] = model
		}
		if row, ok := byID["ollama/flint"]; ok {
			if _, second := byID[legacy]; second {
				t.Fatalf("the app offers the old spelling as a second row: %+v", models)
			}
			if !row.Default || row.Provider != "ollama" {
				t.Fatalf("the legacy default is not marked on ollama/flint: %+v", models)
			}
			if saved, err := os.ReadFile(config.BudgetConfigPath(settings.ProfileDir)); err != nil || string(saved) != `{"model.talk":"`+legacy+`"}` {
				t.Fatalf("listing the models rewrote the saved default to %s (%v)", saved, err)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("models = %+v", models)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
