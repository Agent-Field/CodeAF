package tui3

import (
	"context"
	"strings"
	"testing"

	modelcatalog "github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/crewroute"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/modelsource/sourcestub"
	"github.com/Agent-Field/codeaf/internal/router"
	"github.com/Agent-Field/codeaf/internal/tui2/tokens"
)

// C1 and C2 exercise the crew command because a pin must survive a fresh read
// for the crew screen to name it, while the same command refuses unlisted tags.
func TestCrewSnapshotOllamaPin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEAF_HOME", t.TempDir())
	a, dir := crewLab(t)
	stub := sourcestub.New("flint:latest", "qwen3:8b")
	t.Cleanup(stub.Close)
	source := testModelSource(t, "ollama")
	source.Address = stub.URL()
	outcome, err := config.ConnectService(context.Background(), dir, config.PersistedSource{
		ID: "ollama", Written: "ollama", Order: 1,
	}, source, nil)
	if err != nil || outcome.Kind != modelsource.OutcomeConnected {
		t.Fatalf("Ollama connection = %+v, %v", outcome, err)
	}
	connected, ok := config.ResolveSources(dir, config.APIKeyAt(dir), config.DefaultBaseURL).ByID("ollama")
	if !ok {
		t.Fatal("Ollama connection was not saved")
	}
	var models []modelcatalog.Model
	for _, id := range outcome.ModelIDs {
		models = append(models, modelcatalog.Model{ID: id})
	}
	if err := modelcatalog.Remember(config.CatalogOptionsFor(connected, dir), models); err != nil {
		t.Fatal(err)
	}
	const refusal = "could not pin the worker · \"latest\" is not a thinking level. Add `low`, `medium`, `high` to a model id, or leave the level off"
	typeLine(t, a, "/crew pin worker ollama/unlisted:latest")
	if got := lastNote(t, a); got != refusal {
		t.Errorf("unlisted pin note = %q, want %q", got, refusal)
	}
	const id = "ollama/flint:latest"
	typeLine(t, a, "/crew pin worker "+id)
	if pin, ok := config.CrewPinAt(dir, crewroute.Worker); !ok || pin.Model != id {
		t.Fatalf("saved worker pin = %+v, present=%v; note: %s", pin, ok, lastNote(t, a))
	}
	if screen, want := crewScreen(a), "worker    "+a.icon(tokens.GPinned)+" flint:latest"; !strings.Contains(screen, want) {
		t.Errorf("crew screen missing %q:\n%s", want, screen)
	}
}

// THE CREW PANEL'S SCREENS, PINNED WORD FOR WORD. Each is the plain text of the
// block exactly as the overlay draws it at one width, over the catalog crewLab
// routes on, so a change to what any of them says — a column moved, a word
// respelled, a warning that grew a second copy — fails here and prints both
// screens. The marks are the vocabulary's, asked of the surface ({pin}, {tick},
// {fail}, {star}, {off}), because which repertoire draws them is the terminal's
// business and not the screen's. The paint is not pinned: the tests beside
// these assert colour where colour is the subject.

// crewSnap compares a screen against the one it is pinned to.
func crewSnap(t *testing.T, a *app, name, want string) {
	t.Helper()
	want = strings.NewReplacer(
		"{pin}", a.icon(tokens.GPinned), "{tick}", a.icon(tokens.GSettled),
		"{fail}", a.icon(tokens.GFailed), "{star}", a.icon(tokens.GRecommended), "{off}", a.icon(tokens.GQueued),
	).Replace(strings.TrimPrefix(want, "\n"))
	if got := crewScreen(a); got != want {
		t.Fatalf("the %s screen moved.\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func TestCrewSnapshotPanel(t *testing.T) {
	a, dir := crewLab(t)
	if err := config.SetCrewPin(dir, crewroute.Checker, "moonshotai/kimi-k3"); err != nil {
		t.Fatal(err)
	}
	typeLine(t, a, "/crew")
	crewSnap(t, a, "panel", `
╭─ crew ───────────────────────────────────────────────────────────────────────────────────── esc ─╮
│› worker    auto · likely glm-5.3-flash                                                           │
│  planner   auto · likely glm-5.3-flash                                                           │
│  checker   {pin} kimi-k3                                                                             │
│                                                                                                  │
│  models    ‹ all › (4)                                                                           │
│  providers {tick} openrouter  +                                                                       │
│  cap       per task $5 · crew daily cap none                                                     │
│            the daily limit, $500, still covers everything codeaf spends · /budget                │
╰─ enter change · esc close · ? keys ──────────────────────────────────────────────────────────────╯`)
}

// A WEAK PINNED CHECKER IS WARNED ABOUT BY NAME, under the rows, however strong
// the other allowed models are: the pin is what runs.
func TestCrewSnapshotWeakPinnedChecker(t *testing.T) {
	a, dir := crewLab(t)
	if err := config.SetCrewPin(dir, crewroute.Checker, "deepseek/deepseek-v4-flash"); err != nil {
		t.Fatal(err)
	}
	typeLine(t, a, "/crew")
	crewSnap(t, a, "weak pinned checker", `
╭─ crew ───────────────────────────────────────────────────────────────────────────────────── esc ─╮
│› worker    auto · likely glm-5.3-flash                                                           │
│  planner   auto · likely glm-5.3-flash                                                           │
│  checker   {pin} deepseek-v4-flash                                                                   │
│                                                                                                  │
│  models    ‹ all › (4)                                                                           │
│  providers {tick} openrouter  +                                                                       │
│  cap       per task $5 · crew daily cap none                                                     │
│            the daily limit, $500, still covers everything codeaf spends · /budget                │
│  checker pinned to deepseek-v4-flash · open-ended work will be checked weakly                    │
╰─ enter change · esc close · ? keys ──────────────────────────────────────────────────────────────╯`)
}

func TestCrewSnapshotSeatList(t *testing.T) {
	a, _ := crewLab(t)
	typeLine(t, a, "/crew")
	drive(t, a, key("enter"))
	crewSnap(t, a, "seat list", `
╭─ crew · worker ──────────────────────────────────────────────────────────────────────────── esc ─╮
│›   auto — codeaf picks per task                                                                  │
│  {star} z-ai/glm-5.3-flash  $0.15/$0.5 per M · openrouter · suggested                                 │
│    anthropic/claude-opus-5  $5/$25 per M · openrouter                                            │
│    deepseek/deepseek-v4-flash  $0.082/$0.16 per M · openrouter                                   │
│    moonshotai/kimi-k3  $3/$15 per M · openrouter                                                 │
╰─ type to filter · enter pick · → routes · esc back ──────────────────────────────────────────────╯`)
}

func TestCrewSnapshotRefusal(t *testing.T) {
	a, dir := crewLab(t)
	if err := config.SetCrewAllowed(dir, "open"); err != nil {
		t.Fatal(err)
	}
	typeLine(t, a, "/crew")
	drive(t, a, key("enter"))
	typeText(t, a, "opus")
	drive(t, a, key("enter"))
	crewSnap(t, a, "refusal", `
╭─ crew · worker ──────────────────────────────────────────────────────────────────────────── esc ─╮
│›   anthropic/claude-opus-5  $5/$25 per M · openrouter · not allowed                              │
│  {fail} claude-opus-5 is not in your allowed models (open) — enter to allow it                        │
╰─ type to filter · enter pick · → routes · esc back ──────────────────────────────────────────────╯`)
}

func TestCrewSnapshotPriceBeingTyped(t *testing.T) {
	a, _ := crewLab(t)
	typeLine(t, a, "/crew")
	drive(t, a, key("down"), key("down"), key("down"), key("right"), key("right"), key("enter"), key("ctrl+u"))
	typeText(t, a, "0.5")
	crewSnap(t, a, "price being typed", `
╭─ crew ───────────────────────────────────────────────────────────────────────────────────── esc ─╮
│  worker    auto · likely glm-5.3-flash                                                           │
│  planner   auto · likely glm-5.3-flash                                                           │
│  checker   auto · likely glm-5.3-flash                                                           │
│                                                                                                  │
│› models    ‹ price ›  ≤ $[ 0.5 ] in / $[ 5 ] out (2)  {tick}                                          │
│  providers {tick} openrouter  +                                                                       │
│  cap       per task $5 · crew daily cap none                                                     │
│            the daily limit, $500, still covers everything codeaf spends · /budget                │
╰─ enter change · esc close · ? keys ──────────────────────────────────────────────────────────────╯`)
}

func TestCrewSnapshotChecklist(t *testing.T) {
	a, dir := crewLab(t)
	if err := config.SetCrewAllowed(dir, "≤1/5"); err != nil {
		t.Fatal(err)
	}
	typeLine(t, a, "/crew")
	drive(t, a, key("down"), key("down"), key("down"), key("right"), key("enter"))
	crewSnap(t, a, "checklist", `
╭─ crew · allowed models · 2 of 4 ─────────────────────────────────────────────────────────── esc ─╮
│› {tick} z-ai/glm-5.3-flash  $0.15/$0.5 per M                                                          │
│    moonshotai/kimi-k3  $3/$15 per M                                                              │
│  {tick} deepseek/deepseek-v4-flash  $0.082/$0.16 per M                                                │
│    anthropic/claude-opus-5  $5/$25 per M                                                         │
╰─ type to filter · space or enter tick · esc back ────────────────────────────────────────────────╯`)
}

func TestCrewSnapshotNarrow(t *testing.T) {
	a, dir := crewLab(t)
	if err := config.SetCrewPin(dir, crewroute.Checker, "moonshotai/kimi-k3"); err != nil {
		t.Fatal(err)
	}
	a.width = 56
	typeLine(t, a, "/crew")
	crewSnap(t, a, "narrow", `
╭─ crew ───────────────────────────────────────── esc ─╮
│› worker    auto                                      │
│  planner   auto                                      │
│  checker   {pin} kimi-k3                                 │
│                                                      │
│  models    ‹ all › (4)                               │
│  providers {tick} openrouter  +                           │
│  cap       per task $5 · crew daily cap none         │
│            the daily limit, $500, still covers       │
│            everything codeaf spends · /budget        │
╰─ enter change · esc close · ? keys ──────────────────╯`)
}

func TestCrewSnapshotNoProviders(t *testing.T) {
	a, _ := crewLab(t)
	t.Setenv(config.APIKeyEnv, "")
	typeLine(t, a, "/crew")
	crewSnap(t, a, "no providers", `
╭─ crew ───────────────────────────────────────────────────────────────────────────────────── esc ─╮
│› worker    auto                                                                                  │
│  planner   auto                                                                                  │
│  checker   auto                                                                                  │
│                                                                                                  │
│  models    ‹ all › (0)                                                                           │
│  providers +                                                                                     │
│  cap       per task $5 · crew daily cap none                                                     │
│            the daily limit, $500, still covers everything codeaf spends · /budget                │
│  no providers connected — /connect adds one                                                      │
╰─ enter change · esc close · ? keys ──────────────────────────────────────────────────────────────╯`)
}

func TestCrewSnapshotUndoOffer(t *testing.T) {
	a, _ := crewLab(t)
	typeLine(t, a, "/crew")
	drive(t, a, key("down"), key("down"), key("down"), key("right"))
	crewSnap(t, a, "undo offer", `
╭─ crew ───────────────────────────────────────────────────────────────────────────────────── esc ─╮
│  worker    auto · likely glm-5.3-flash                                                           │
│  planner   auto · likely glm-5.3-flash                                                           │
│  checker   auto · likely glm-5.3-flash                                                           │
│                                                                                                  │
│› models    ‹ open › (3)  {tick}                                                                       │
│  providers {tick} openrouter  +                                                                       │
│  cap       per task $5 · crew daily cap none                                                     │
│            the daily limit, $500, still covers everything codeaf spends · /budget                │
╰─ enter change · esc close · ? keys ───────────────────────────────────────────────────── z undo ─╯`)
}

func TestCrewSnapshotProvidersRow(t *testing.T) {
	a, dir := crewProvidersLab(t)
	if err := config.SetCrewProviderOn(dir, "ollama", false); err != nil {
		t.Fatal(err)
	}
	crewToProviders(t, a)
	crewSnap(t, a, "providers row", `
╭─ crew ───────────────────────────────────────────────────────────────────────────────────── esc ─╮
│  worker    auto · likely glm-5.3-flash                                                           │
│  planner   auto · likely glm-5.3-flash                                                           │
│  checker   auto · likely glm-5.3-flash                                                           │
│                                                                                                  │
│  models    ‹ all › (4)                                                                           │
│› providers {tick} openrouter  {tick} z-ai sub  {off} ollama local  {tick} my-vllm  +                                │
│  cap       per task $5 · crew daily cap none                                                     │
│            the daily limit, $500, still covers everything codeaf spends · /budget                │
╰─ enter change · space toggle · esc close · ? keys ───────────────────────────────────────────────╯`)
}

func TestCrewSnapshotProvidersList(t *testing.T) {
	a, dir := crewProvidersLab(t)
	if err := config.SetCrewProviderOn(dir, "ollama", false); err != nil {
		t.Fatal(err)
	}
	// A task whose worker and planner rode OpenRouter and whose checker rode the
	// plan: the whole of its cost is OpenRouter's.
	record := router.CrewRecord{TaskClass: "bugfix", Seats: map[string]string{"worker": "a", "planner": "b", "checker": "c"},
		Providers: map[string]string{"worker": "openrouter", "planner": "openrouter", "checker": "z-ai"},
		Kinds:     map[string]string{"worker": "metered", "planner": "metered", "checker": "plan"}}
	router.LogCrewDecision(config.ProfilePath(dir, ""), "crew:snap", record, nil)
	router.LogCrewOutcome(config.ProfilePath(dir, ""), "crew:snap", record, router.CrewAccepted, 0.21)
	crewToProviders(t, a)
	drive(t, a, key("enter"))
	crewSnap(t, a, "providers list", `
╭─ crew · providers · 3 of 4 on ───────────────────────────────────────────────────────────── esc ─╮
│› {tick} openrouter  api key          4 models  · today $0.210   on                                    │
│  {tick} z-ai        subscription     1 model   · nothing today  on                                    │
│  {off} ollama      local            0 models  · nothing today  off                                   │
│  {tick} my-vllm     custom endpoint  pins only · nothing today  on                                    │
│                                                                                                  │
│  free routes  off · rate-limited, may log prompts                                                │
╰─ space or enter toggle · esc back ───────────────────────────────────────────────────────────────╯`)
}

func TestCrewSnapshotFreeRoutesOn(t *testing.T) {
	a, _ := crewLab(t)
	crewToProviders(t, a)
	drive(t, a, key("enter"), key("down"), key(" "))
	crewSnap(t, a, "free routes on", `
╭─ crew · providers · 1 of 1 on ───────────────────────────────────────────────────────────── esc ─╮
│  {tick} openrouter  api key  4 models · nothing today  on                                             │
│                                                                                                  │
│› free routes  on · rate-limited, may log prompts  {tick}                                              │
╰─ space or enter toggle · esc back ────────────────────────────────────────────────────── z undo ─╯`)
}
