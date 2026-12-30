package config

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/crewroute"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/modelsource/sourcestub"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func TestContract3ExistingOpenRouterCollisionForOllamaWorkerPin(t *testing.T) {
	dir := crewProfile(t)
	t.Setenv("CODEAF_HOME", dir)
	local := sourcestub.New("flint:latest")
	defer local.Close()
	router := sourcestub.New("ollama/flint")
	defer router.Close()
	source := vendoredSource(t, "ollama")
	outcome, err := ConnectService(t.Context(), dir, PersistedSource{ID: source.ID, Written: source.Written, Address: local.URL()}, source, nil)
	if err != nil || !outcome.Listed {
		t.Fatalf("connect Ollama = %+v, %v", outcome, err)
	}
	rows := append(CrewCatalog(), catalog.Model{ID: "ollama/flint", PromptPrice: 0.000001, CompletionPrice: 0.000002, Parameters: []string{"tools"}, ContextLength: 128_000})
	CrewCatalog = func() []catalog.Model { return rows }
	if err := SetCrewPin(dir, crewroute.Worker, "ollama/flint"); err != nil {
		t.Fatal(err)
	}
	seats, err := ResolveSeats(dir, SeatFlags{}, CrewAsk{Task: crewroute.Task{Text: fixTask}})
	if err != nil {
		t.Fatal(err)
	}
	sources := ResolveSources(dir, APIKeyAt(dir), router.URL())
	cfg := ClientConfigFor(sources, seats.Work.Model)
	if cfg.SourceID != modelsource.DefaultID || cfg.Model != "ollama/flint" || cfg.BaseURL != router.URL() {
		t.Fatalf("worker model %q resolved to source %q, wire model %q and base %q", seats.Work.Model, cfg.SourceID, cfg.Model, cfg.BaseURL)
	}
	client, err := provider.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CompleteWithMessages(t.Context(), []ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "hello"}}}}); err != nil {
		t.Fatal(err)
	}
	for _, req := range local.Requests() {
		if req.Method == http.MethodPost {
			t.Fatal("Ollama received the worker's completion request")
		}
	}
	for _, req := range router.Requests() {
		if req.Method == http.MethodPost && req.Path == "/v1/chat/completions" {
			var body struct{ Model string }
			if err := json.Unmarshal(req.Body, &body); err != nil || body.Model != "ollama/flint" {
				t.Fatalf("OpenRouter completion body = %s, decode error = %v", req.Body, err)
			}
			t.Logf("worker %q reached OpenRouter %s with model %q", seats.Work.Model, req.Path, body.Model)
			return
		}
	}
	t.Fatal("OpenRouter received no completion request")
}

func TestContract1OllamaConnectListsBareIDs(t *testing.T) {
	local := sourcestub.New("flint:latest", "flint", "qwen3:8b", "hf.co/user/repo:latest")
	defer local.Close()
	dir := t.TempDir()
	source := vendoredSource(t, "ollama")
	outcome, err := ConnectService(t.Context(), dir, PersistedSource{ID: source.ID, Written: "local-runner", Address: local.URL()}, source, nil)
	want := []string{"flint", "qwen3:8b", "hf.co/user/repo"}
	if err != nil || !outcome.Listed || outcome.Models != len(want) || !reflect.DeepEqual(outcome.ModelIDs, want) {
		t.Fatalf("connect listing = %+v, %v, want %v", outcome, err, want)
	}
}

func TestContract4OtherSourcesKeepProbeIDs(t *testing.T) {
	server := sourcestub.New("flint:latest", "flint", "qwen3:8b", "flint:latest")
	defer server.Close()
	want := []string{"flint:latest", "flint", "qwen3:8b", "flint:latest"}
	for _, id := range []string{modelsource.CustomID, modelsource.DefaultID} {
		t.Run(id, func(t *testing.T) {
			source := modelsource.DefaultSource(server.URL())
			if id == modelsource.CustomID {
				source = vendoredSource(t, id)
			}
			outcome, _, ok := ProveService(t.Context(), PersistedSource{ID: source.ID, Address: server.URL()}, source, "sk-test-0123456789abcdef")
			if !ok || !outcome.Listed || outcome.Models != len(want) || !reflect.DeepEqual(outcome.ModelIDs, want) {
				t.Fatalf("probe listing = %+v, want %v", outcome, want)
			}
		})
	}
}

func TestContract5ReachableDefaultResolvesLegacyOllamaID(t *testing.T) {
	f := defaultsFixture{
		services: []modelsource.Connected{{Source: vendoredSource(t, "ollama")}},
		models: map[string][]catalog.Model{"ollama": {
			{ID: "other"}, {ID: "flint"},
		}},
	}
	const legacy = "ollama/flint:latest"
	if got := f.pick(SlotTalk, "", legacy); got != "ollama/flint" {
		t.Fatalf("legacy chat default resolves to %q", got)
	}
	if got := f.pick(SlotFallback, "", legacy); got != "ollama/other" {
		t.Fatalf("fallback treats the selected model as a different row: %q", got)
	}
	f.models["ollama"] = append(f.models["ollama"], catalog.Model{ID: "flint:latest"})
	if got := f.pick(SlotTalk, "", legacy); got != legacy {
		t.Fatalf("exact listed id lost to fallback: %q", got)
	}
}
