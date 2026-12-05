package tui3

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	modelcatalog "github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/crewroute"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/modelsource/sourcestub"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func TestContract1And2OllamaPickerSelectionsSurviveRestartAndReachTheWire(t *testing.T) {
	local := sourcestub.New("flint:latest", "qwen3:8b", "hf.co/user/repo:latest")
	defer local.Close()
	a, dir := crewLab(t)
	t.Setenv("CODEAF_HOME", dir)
	source := testModelSource(t, "ollama")
	draft := modelConnectDraft{source: source, row: config.PersistedSource{
		ID: source.ID, Written: source.Written, Address: local.URL(),
	}}
	msg := a.beginModelConnect(draft)().(modelConnectResultMsg)
	if msg.err != nil || !msg.outcome.Listed {
		t.Fatalf("connecting Ollama: %+v", msg)
	}
	a.adoptModelConnectResult(msg)

	const want = "ollama/flint"
	a.openSettings()
	cursorTo(t, a, config.KeyTierReflexModel)
	drive(t, a, key("enter"))
	if a.sheet.sel == nil || !slices.Contains(pickedIDs(a.sheet.sel), want) {
		t.Fatalf("the reflex picker does not offer %s", want)
	}
	for _, r := range "flint" {
		drive(t, a, key(string(r)))
	}
	if got := pickedIDs(a.sheet.sel); !slices.Equal(got, []string{want}) {
		t.Fatalf("filtering the reflex picker for flint shows %v", got)
	}
	drive(t, a, key("enter"))
	if got := config.TierModelAt(dir, config.ModelTierReflex); got != want {
		t.Fatalf("reflex model = %q, want %q", got, want)
	}

	j := &crewJourney{t: t, a: a}
	checkWorker := func() {
		t.Helper()
		j.keys("enter")
		if pick := a.crewUI.pick; pick == nil || pick.seat != crewroute.Worker ||
			!slices.ContainsFunc(pick.rows, func(row crewPickRow) bool { return row.offer.Model.ID == want }) {
			t.Fatalf("the worker picker does not offer %s: %s", want, crewScreen(a))
		}
	}
	toProviders(t, a)
	door := slices.IndexFunc(a.sheet.items, func(item sheetItem) bool { return item.crewDoor })
	if door < 0 {
		t.Fatal("Settings has no seats row")
	}
	a.sheet.cursor = door
	j.keys("enter")
	checkWorker()
	j.keys("esc", "esc", "esc")

	j.open()
	checkWorker()
	j.typed("flint")
	j.keys("enter")

	sources := config.ResolveSources(dir, "", "")
	service, found := sources.ByID("ollama")
	if !found || service.Address != local.URL() {
		t.Fatalf("reloaded Ollama service = %+v, found = %v", service, found)
	}
	reopened := newApp(t.Context(), Options{ProfileDir: dir, Sources: sources})
	reopened.learnModelLists()
	if rows := reopened.modelList(); !slices.ContainsFunc(rows, func(row Model) bool { return row.ID == want }) ||
		!slices.ContainsFunc(rows, func(row Model) bool { return row.ID == "ollama/hf.co/user/repo" }) {
		t.Fatalf("reopened picker rows = %+v", rows)
	}
	if got := config.TierModelAt(dir, config.ModelTierReflex); got != want {
		t.Fatalf("reopened reflex model = %q", got)
	}
	pin, ok := config.CrewPinAt(dir, crewroute.Worker)
	if !ok || pin.Model != want {
		t.Fatalf("reopened worker pin = %+v, found = %v", pin, ok)
	}

	client, err := provider.NewClient(config.ClientConfigFor(sources, pin.Model))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CompleteWithMessages(t.Context(), []ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "hello"}}}}); err != nil {
		t.Fatal(err)
	}
	for _, req := range local.Requests() {
		if req.Method == http.MethodPost && req.Path == "/v1/chat/completions" {
			if got := completionModel(t, req); got != "flint" {
				t.Fatalf("Ollama received model %q", got)
			}
			return
		}
	}
	t.Fatal("Ollama received no completion")
}

func TestContract5LegacyOllamaChatModelResolvesToItsListedRow(t *testing.T) {
	dir := t.TempDir()
	source := testModelSource(t, "ollama")
	source.Written = "local-runner"
	sources := modelsource.NewSet(testDefaultService("test-key"), modelsource.Connected{Source: source, Address: source.Address})
	const legacy = "local-runner/flint:latest"
	if err := config.WriteChatModel(dir, legacy); err != nil {
		t.Fatal(err)
	}
	a := modelServiceTestApp(t, dir, legacy, sources, []Model{{ID: "openai/other"}})
	a.sourceModels["ollama"] = []Model{{ID: "other"}, {ID: "flint", ContextLength: 32000}}
	rows := a.modelList()
	if got, ok := availableConversationModel(config.ChatModelAt(dir), rows); !ok || got.ID != "local-runner/flint" || got.ContextLength != 32000 {
		t.Fatalf("legacy model resolves to %+v, found = %v", got, ok)
	}
	if got, ok := runOnlyModel("missing", legacy, rows); !ok || got.ID != "local-runner/flint" {
		t.Fatalf("running legacy model resolves to %+v, found = %v", got, ok)
	}
	rows = append(rows, Model{ID: legacy, ContextLength: 16000})
	if got, ok := availableConversationModel(legacy, rows); !ok || got.ID != legacy || got.ContextLength != 16000 {
		t.Fatalf("exact row lost to fallback: %+v, found = %v", got, ok)
	}
	if saved := config.ChatModelAt(dir); saved != legacy {
		t.Fatalf("resolving the saved model rewrote it to %q", saved)
	}
}

func TestContract5OldPickerCacheReadsBare(t *testing.T) {
	t.Setenv("CODEAF_HOME", t.TempDir())
	const source, base = "ollama", "http://localhost:11434/v1"
	path := ModelCachePathFor(source, base)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	rows := []Model{{ID: "flint:latest", ContextLength: 32000}, {ID: "flint", ContextLength: 16000}, {ID: "hf.co/user/repo:latest"}}
	raw, err := json.Marshal(modelCache{Owner: modelcatalog.CacheKey(source, base), Models: rows})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		got := CachedModelsFor(source, base)
		if len(got) != 2 || got[0].ID != "flint" || got[0].ContextLength != 32000 || got[1].ID != "hf.co/user/repo" {
			t.Fatalf("picker cache = %+v", got)
		}
	}
	check()
	if err := WriteModelCacheFor(source, base, rows); err != nil {
		t.Fatal(err)
	}
	check()
}
