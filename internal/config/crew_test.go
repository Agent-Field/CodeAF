package config

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/crewroute"
)

// rawCrewRow is one row of the profile file as an older build reads it: the
// stored string itself, not this build's reading of it.
func rawCrewRow(t *testing.T, dir, key string) string {
	t.Helper()
	raw, err := os.ReadFile(BudgetConfigPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	var rows map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	var value string
	if err := json.Unmarshal(rows[key], &value); err != nil {
		t.Fatal(err)
	}
	return value
}

// crewProfile is a profile with an OpenRouter key and a small catalog, the
// ordinary state a crew is routed in. Every variable a seat or a key reads
// is cleared so the machine running the test cannot answer for it.
func crewProfile(t *testing.T) string {
	t.Helper()
	for _, name := range []string{APIKeyEnv, "OPENAI_API_KEY", ModelEnv, PlanModelEnv, CheckModelEnv, "CODEAF_BASE_URL",
		"DEEPSEEK_API_KEY", "ZHIPU_API_KEY", "MOONSHOT_API_KEY", "MINIMAX_API_KEY", "DASHSCOPE_API_KEY",
		"AIAND_API_KEY", "AIMLAPI_API_KEY"} {
		t.Setenv(name, "")
	}
	dir := t.TempDir()
	if err := WriteAPIKey(dir, "sk-or-v1-crewtest-0123456789"); err != nil {
		t.Fatal(err)
	}
	previous := CrewCatalog
	t.Cleanup(func() { CrewCatalog = previous })
	rows := []catalog.Model{
		{ID: "z-ai/glm-5.3-flash", CanonicalSlug: "z-ai/glm-5.3-flash-20260826", OpenWeights: true, PromptPrice: 1.5e-7, CompletionPrice: 5e-7, CacheReadPrice: 5e-8,
			IntelligenceIndex: 41.8, CodingIndex: 71.5, AgenticIndex: 50.9, ArenaElo: 1348, ContextLength: 1310720, Parameters: []string{"tools"}},
		{ID: "moonshotai/kimi-k3", CanonicalSlug: "moonshotai/kimi-k3-20260715", OpenWeights: true, PromptPrice: 3e-6, CompletionPrice: 1.5e-5, CacheReadPrice: 3e-7,
			IntelligenceIndex: 43.6, CodingIndex: 76.2, AgenticIndex: 50, ArenaElo: 1421, ContextLength: 1048576, Parameters: []string{"tools"}},
		{ID: "deepseek/deepseek-v4-flash", CanonicalSlug: "deepseek/deepseek-v4-flash-20260423", OpenWeights: true, PromptPrice: 8.246e-8, CompletionPrice: 1.6492e-7, CacheReadPrice: 1.6492e-8,
			IntelligenceIndex: 24.2, CodingIndex: 56.2, AgenticIndex: 22.2, ArenaElo: 1216, ContextLength: 1048576, Parameters: []string{"tools"}},
		{ID: "anthropic/claude-opus-5", CanonicalSlug: "anthropic/claude-opus-5-20260723", PromptPrice: 5e-6, CompletionPrice: 2.5e-5, CacheReadPrice: 5e-7,
			IntelligenceIndex: 50.8, CodingIndex: 78, AgenticIndex: 56.5, ArenaElo: 1372, ContextLength: 1000000, Parameters: []string{"tools"}},
		{ID: "vendor/no-tools", PromptPrice: 1e-9, CompletionPrice: 1e-9, Parameters: []string{"temperature"}},
		{ID: "vendor/unpriced", PriceUnknown: true, Parameters: []string{"tools"}},
	}
	CrewCatalog = func() []catalog.Model { return rows }
	// These are Auto's tests, so the profile has opted in to Auto: an untouched
	// profile runs every role on the workspace default model
	// (taskmodels_default_test.go).
	if err := writeProfileValue(dir, KeyTaskModelsMode, string(crewroute.ModeAuto)); err != nil {
		t.Fatal(err)
	}
	return dir
}

const (
	fixTask  = "fix: crash when the config file is empty\n\nTraceback (most recent call last):\nValueError: empty"
	openTask = "Add a --json flag to the status command so scripts can read it"
)

func TestAnAutoProfileRoutesEverySeat(t *testing.T) {
	dir := crewProfile(t)
	seats, err := ResolveSeats(dir, SeatFlags{}, CrewAsk{Task: crewroute.Task{Text: fixTask}})
	if err != nil {
		t.Fatal(err)
	}
	// A fix: the model the catalog reads as able for its price in every seat —
	// the cheaper v4-flash publishes weaker indexes, and a checker's ability
	// must reach the floor.
	for seat, want := range map[Seat]string{seats.Work: "z-ai/glm-5.3-flash", seats.Plan: "z-ai/glm-5.3-flash", seats.Check: "z-ai/glm-5.3-flash"} {
		if seat.Source != SeatRouted || seat.Model != want {
			t.Errorf("%s: %+v, want routed to %s on a fix", seat.Role, seat, want)
		}
	}
	if seats.Crew == nil || seats.Crew.Class != crewroute.Bugfix {
		t.Fatalf("crew %+v, want a bugfix decision", seats.Crew)
	}
	fixEst := seats.Crew.EstUSD
	seats, err = ResolveSeats(dir, SeatFlags{}, CrewAsk{Task: crewroute.Task{Text: openTask}})
	if err != nil {
		t.Fatal(err)
	}
	if seats.Work.Model != "z-ai/glm-5.3-flash" || seats.Crew.EstUSD <= fixEst {
		t.Errorf("open-ended: worker %s at $%.3f; want the flash worker on a dearer crew than the fix's $%.3f",
			seats.Work.Model, seats.Crew.EstUSD, fixEst)
	}
	for _, m := range []string{seats.Work.Model, seats.Plan.Model, seats.Check.Model} {
		if strings.Contains(m, "opus") || strings.Contains(m, "fable") {
			t.Errorf("a seat fell to %s", m)
		}
	}
}

// THE CHECK SEAT NEVER QUIETLY INHERITS THE PLANNER. A person who pinned the
// planner said something about planning; the checker is routed for the task.
func TestAPlanFlagDoesNotSeatTheChecker(t *testing.T) {
	dir := crewProfile(t)
	seats, err := ResolveSeats(dir, SeatFlags{PlanModel: "anthropic/claude-opus-5"}, CrewAsk{Task: crewroute.Task{Text: fixTask}})
	if err != nil {
		t.Fatal(err)
	}
	if seats.Plan.Source != SeatFlag || seats.Plan.Model != "anthropic/claude-opus-5" {
		t.Errorf("planner %+v, want the flag", seats.Plan)
	}
	if seats.Check.Source != SeatRouted || seats.Check.Model == "anthropic/claude-opus-5" {
		t.Errorf("checker %+v inherited the planner's flag", seats.Check)
	}
	if !seats.Crew.Seat(crewroute.Planner).Pinned {
		t.Error("the flag did not reach the router as a one-task pin")
	}
}

func TestTheLadderFlagThenEnvThenPinThenRouter(t *testing.T) {
	dir := crewProfile(t)
	if err := SetCrewPin(dir, crewroute.Checker, "moonshotai/kimi-k3"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(ModelEnv, "deepseek/deepseek-v4-flash")
	seats, err := ResolveSeats(dir, SeatFlags{}, CrewAsk{Task: crewroute.Task{Text: fixTask}})
	if err != nil {
		t.Fatal(err)
	}
	if seats.Work.Source != SeatEnv || seats.Work.Rung() != ModelEnv {
		t.Errorf("worker %+v, want the variable", seats.Work)
	}
	if seats.Check.Source != SeatPinned || seats.Check.Model != "moonshotai/kimi-k3" {
		t.Errorf("checker %+v, want the profile pin", seats.Check)
	}
	if seats.Plan.Source != SeatRouted {
		t.Errorf("planner %+v, want routed", seats.Plan)
	}
	seats, _ = ResolveSeats(dir, SeatFlags{Model: "z-ai/glm-5.3-flash"}, CrewAsk{Task: crewroute.Task{Text: fixTask},
		Pins: map[crewroute.Seat]CrewPin{crewroute.Checker: {Model: "deepseek/deepseek-v4-flash"}}})
	if seats.Work.Source != SeatFlag {
		t.Errorf("a flag lost to the variable: %+v", seats.Work)
	}
	if seats.Check.Model != "deepseek/deepseek-v4-flash" || seats.Check.Source != SeatPinned {
		t.Errorf("a one-task --pin lost to the profile pin: %+v", seats.Check)
	}
	// And the one-task pin did not persist.
	if pin, _ := CrewPinAt(dir, crewroute.Checker); pin.Model != "moonshotai/kimi-k3" {
		t.Errorf("the profile pin moved to %q", pin.Model)
	}
}

func TestPinsRoundTripAndAreKeptOutsideTheRule(t *testing.T) {
	dir := crewProfile(t)
	if err := SetCrewPin(dir, crewroute.Worker, "z-ai/glm-5.3-flash@openrouter"); err != nil {
		t.Fatal(err)
	}
	pin, ok := CrewPinAt(dir, crewroute.Worker)
	if !ok || pin.Model != "z-ai/glm-5.3-flash" || pin.Provider != "openrouter" {
		t.Fatalf("pin read back %+v, %v", pin, ok)
	}
	if got := mustRow(t, registry(t, dir), KeyTierWorkerModel).Value(); got != "z-ai/glm-5.3-flash@openrouter" {
		t.Errorf("the worker row reads %q", got)
	}
	if got := rawCrewRow(t, dir, KeyTierWorkerModel); got != "z-ai/glm-5.3-flash" {
		t.Errorf("the older build's tier row reads %q", got)
	}
	if got := rawCrewRow(t, dir, "models.crew.route.worker"); got != "z-ai/glm-5.3-flash@openrouter" {
		t.Errorf("the route row reads %q", got)
	}
	if err := SetCrewAllowed(dir, "open"); err != nil {
		t.Fatal(err)
	}
	if err := SetCrewPin(dir, crewroute.Planner, "anthropic/claude-opus-5"); err == nil || !strings.Contains(err.Error(), "outside the models you allow") {
		t.Errorf("a closed model pinned under `open`: %v", err)
	}
	if err := SetCrewPin(dir, crewroute.Planner, "moonshotai/kimi-k3@fireworks"); err == nil || !strings.Contains(err.Error(), "not a connected provider") {
		t.Errorf("a pin on an unconnected provider: %v", err)
	}
	// A RULE THAT LEAVES A PIN OUTSIDE IS WRITTEN AND THE PIN IS KEPT (V79): the
	// role reads as set aside, and a task routes it until the person allows the
	// model again or unpins it.
	if err := SetCrewAllowed(dir, "≤0.1/0.2"); err != nil {
		t.Fatalf("a rule that leaves the worker pin outside: %v", err)
	}
	if pin, ok := CrewPinAt(dir, crewroute.Worker); !ok || pin.Model != "z-ai/glm-5.3-flash" {
		t.Fatalf("the pin was not kept: %+v %v", pin, ok)
	}
	if !CrewPinBlockedAt(dir, crewroute.Worker) {
		t.Error("a pin outside the rule does not read as set aside")
	}
	if err := SetCrewAllowed(dir, "open"); err != nil {
		t.Fatal(err)
	}
	if err := SetCrewPin(dir, crewroute.Worker, "auto"); err != nil {
		t.Fatal(err)
	}
	if _, ok := CrewPinAt(dir, crewroute.Worker); ok {
		t.Error("`auto` did not unpin the worker")
	}
	if _, held := persistedValue(dir, "models.crew.route.worker"); held {
		t.Error("unpin left the route row")
	}
	if got := mustRow(t, registry(t, dir), KeyTierWorkerModel).Value(); got != CrewAuto {
		t.Errorf("an unpinned worker row reads %q, want auto", got)
	}
}

// A ROUTE PIN THIS BUILD WROTE INTO A TIER ROW IS SPLIT ONCE, SILENTLY: the
// row keeps the model an older build can send, the route moves to its own row,
// a second start writes nothing, undo restores the route, and a route left
// behind by an older build that changed the model is not applied to the new one.
func TestRoutedPinMigrationAndStaleRoute(t *testing.T) {
	dir := crewProfile(t)
	if err := writeProfileValues(dir, map[string]any{KeyTierHighModel: "moonshotai/kimi-k3@openrouter"}); err != nil {
		t.Fatal(err)
	}
	if pin, ok := CrewPinAt(dir, crewroute.Checker); !ok || pin.String() != "moonshotai/kimi-k3@openrouter" {
		t.Fatalf("a pin before migration: %+v, %v", pin, ok)
	}
	if line, err := MigrateCrew(dir); err != nil || line != "" {
		t.Fatalf("split migration: %q, %v", line, err)
	}
	if got := rawCrewRow(t, dir, KeyTierHighModel); got != "moonshotai/kimi-k3" {
		t.Errorf("model row: %q", got)
	}
	if got := rawCrewRow(t, dir, "models.crew.route.checker"); got != "moonshotai/kimi-k3@openrouter" {
		t.Errorf("route row: %q", got)
	}
	before, err := os.ReadFile(BudgetConfigPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	oldTime := time.Unix(1, 0)
	if err := os.Chtimes(BudgetConfigPath(dir), oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if line, err := MigrateCrew(dir); err != nil || line != "" {
		t.Fatalf("second migration: %q, %v", line, err)
	}
	after, err := os.ReadFile(BudgetConfigPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("second migration rewrote the profile")
	}
	info, err := os.Stat(BudgetConfigPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(oldTime) {
		t.Error("second migration touched the profile")
	}
	saved := CrewStateAt(dir)
	if err := SetCrewPin(dir, crewroute.Checker, "moonshotai/kimi-k3"); err != nil {
		t.Fatal(err)
	}
	if _, held := persistedValue(dir, "models.crew.route.checker"); held {
		t.Error("a model-only pin left the route row")
	}
	if err := RestoreCrewState(dir, saved); err != nil {
		t.Fatal(err)
	}
	if pin, ok := CrewPinAt(dir, crewroute.Checker); !ok || pin.Provider != "openrouter" {
		t.Fatalf("undo did not restore the route: %+v, %v", pin, ok)
	}
	if err := writeProfileValues(dir, map[string]any{KeyTierHighModel: "vendor/new"}); err != nil {
		t.Fatal(err)
	}
	if pin, ok := CrewPinAt(dir, crewroute.Checker); !ok || pin.Model != "vendor/new" || pin.Provider != "" {
		t.Fatalf("a stale route followed a new model: %+v, %v", pin, ok)
	}
	if err := ClearCrewPins(dir); err != nil {
		t.Fatal(err)
	}
	if _, held := persistedValue(dir, "models.crew.route.checker"); held {
		t.Error("unpin all left the route row")
	}
}

// The route rows are rows this build reads, so the unread-key notice is quiet
// about them.
func TestCrewRouteRowsAreReadProfileKeys(t *testing.T) {
	dir := crewProfile(t)
	values := map[string]json.RawMessage{}
	for _, key := range []string{"models.crew.route.worker", "models.crew.route.planner", "models.crew.route.checker"} {
		values[key] = json.RawMessage(`"vendor/model@openrouter"`)
	}
	if unread := warnUnreadProfileKeys(dir, values); len(unread) != 0 {
		t.Fatalf("route keys are reported unread: %v", unread)
	}
}

// A HEADLESS CREW LINE SAYS A PIN IN WORDS: `(pinned)`, the word the models
// line above it uses, and never a pictograph a plain terminal or a script
// cannot read.
func TestHeadlessCrewReportNamesAPinInWords(t *testing.T) {
	d := crewroute.Decision{Crew: []crewroute.Pick{
		{Seat: crewroute.Worker, Model: "z-ai/glm-5.3-flash", Send: "z-ai/glm-5.3-flash"},
		{Seat: crewroute.Planner, Model: "z-ai/glm-5.3-flash", Send: "z-ai/glm-5.3-flash"},
		{Seat: crewroute.Checker, Model: "moonshotai/kimi-k3", Send: "moonshotai/kimi-k3", Pinned: true},
	}}
	report := (Seats{Crew: &d}).Report()
	if !strings.Contains(report, "checker kimi-k3 (pinned)") || strings.Contains(report, "📌") {
		t.Fatalf("headless crew report: %q", report)
	}
}

func TestTheAllowedRuleNarrowsTheCandidates(t *testing.T) {
	dir := crewProfile(t)
	ids := func() []string { return crewroute.Names(CrewCandidatesAt(dir)) }
	all := ids()
	for _, want := range []string{"anthropic/claude-opus-5", "z-ai/glm-5.3-flash"} {
		if !slices.Contains(all, want) {
			t.Errorf("all: %v is missing %s", all, want)
		}
	}
	if slices.Contains(all, "vendor/unpriced") {
		t.Errorf("an unpriced row is a candidate: %v", all)
	}
	if err := ModifyCrewAllowed(dir, false, "anthropic"); err != nil {
		t.Fatal(err)
	}
	if got := ids(); slices.Contains(got, "anthropic/claude-opus-5") {
		t.Errorf("-anthropic left %v", got)
	}
	if got := CrewAllowedAt(dir).String(); got != "all -anthropic" {
		t.Errorf("rule reads %q", got)
	}
}

func TestADailyCapPacesAndThenStops(t *testing.T) {
	dir := crewProfile(t)
	if err := SetCrewCap(dir, "1"); err != nil {
		t.Fatal(err)
	}
	previous := CrewHistory
	t.Cleanup(func() { CrewHistory = previous })
	spent := 0.99
	CrewHistory = func(string) CrewDay { return CrewDay{SpentUSD: spent} }
	d, err := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: openTask}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Seat(crewroute.Checker).Model == "moonshotai/kimi-k3" {
		t.Error("at 99% of the cap an open-ended task still bought the dear checker")
	}
	spent = 1.2
	if _, err := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: openTask}}); !errors.Is(err, ErrCrewAtCap) {
		t.Errorf("over the cap: %v, want ErrCrewAtCap", err)
	}
}

func TestALearnedOffsetStartsARedoneClassHigher(t *testing.T) {
	dir := crewProfile(t)
	previous := CrewHistory
	t.Cleanup(func() { CrewHistory = previous })
	CrewHistory = func(string) CrewDay {
		return CrewDay{Offsets: map[string]int{OffsetKey("repo", crewroute.Bugfix): 1}}
	}
	d, err := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: fixTask}, Repo: "repo"})
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: fixTask}, Repo: "elsewhere"})
	if d.Quality <= plain.Quality || d.EstUSD <= plain.EstUSD {
		t.Errorf("a fix class redone here starts at quality %.2f ($%.3f), not above another repository's %.2f ($%.3f)",
			d.Quality, d.EstUSD, plain.Quality, plain.EstUSD)
	}
	if plain.Seat(crewroute.Worker).Model != "z-ai/glm-5.3-flash" {
		t.Errorf("another repository inherited the offset: %s", plain.Seat(crewroute.Worker).Model)
	}
}

// A CONNECTED PLAN IS PREFERRED: its marginal cost is nothing, and the send
// goes out through the plan's own prefix.
func TestAPlanRouteIsFreeAndCollidingIdsKeepTheirRouterSpelling(t *testing.T) {
	dir := crewProfile(t)
	if err := writeProfileValue(dir, keyModelSources, []PersistedSource{{ID: "z-ai", Written: "z-ai", Key: "zai-key-0123456789", Door: "coding-plan", Order: 1}}); err != nil {
		t.Fatal(err)
	}
	var zai CrewProvider
	for _, p := range CrewProvidersAt(dir) {
		if p.ID == "z-ai" {
			zai = p
		}
	}
	if zai.Kind != crewroute.Plan {
		t.Fatalf("z-ai on its coding plan: %+v", zai)
	}
	d, err := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: fixTask}})
	if err != nil {
		t.Fatal(err)
	}
	w := d.Seat(crewroute.Worker)
	if w.Provider != "z-ai" || w.CostUSD != 0 || w.Send != "z-ai/glm-5.4" {
		t.Errorf("worker %+v, want glm-5.4 on the coding plan", w)
	}
	// A z-ai model pinned to OpenRouter is spelled so the call goes there.
	if err := SetCrewPin(dir, crewroute.Planner, "z-ai/glm-5.3-flash@openrouter"); err != nil {
		t.Fatal(err)
	}
	d, _ = RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: fixTask}})
	if p := d.Seat(crewroute.Planner); p.Send != "openrouter/z-ai/glm-5.3-flash" || p.Provider != "openrouter" {
		t.Errorf("planner pinned @openrouter: %+v", p)
	}
}

func TestGLM54WorkerPinUsesTheCodingPlan(t *testing.T) {
	const model = "z-ai/glm-5.4"
	dir := crewProfile(t)
	widenCrewCatalog(t, catalog.Model{ID: model, PromptPrice: 1e-6, CompletionPrice: 4e-6, Parameters: []string{"tools"}})
	if err := WriteSources(dir, []PersistedSource{{ID: "z-ai", Written: "z-ai", Key: "test-key", Door: "coding-plan"}}); err != nil {
		t.Fatal(err)
	}
	seats, err := ResolveSeats(dir, SeatFlags{Model: model}, CrewAsk{Task: crewroute.Task{Text: fixTask}})
	if err != nil {
		t.Fatal(err)
	}
	worker := seats.Crew.Seat(crewroute.Worker)
	if worker.Provider != "z-ai" || worker.Kind != crewroute.Plan || worker.Send != model || worker.CostUSD != 0 {
		t.Fatalf("worker = %+v, want %s at zero marginal cost on the coding plan", worker, model)
	}
}

// A DIRECT CONNECTION REACHES THE CATALOG VENDORS IT ACTUALLY CARRIES, which is
// what [crewVendors] is for: Moonshot's Written is `moonshot` where the catalog
// writes `moonshotai/`, and Codex's is `codex` where the catalog writes `openai/`,
// so neither would ever be offered a Kimi or a GPT without a row naming the
// vendor the catalog actually uses.
//
// THE SEND IS THE ID THAT CONNECTION'S OWN API KNOWS, and that is not always the
// catalog's id with the segment dropped. ai& is the first connection whose own
// API is ITSELF a router — its 2026-10-02 listing named
// `deepseek-ai/deepseek-v4-flash` and `zai-org/glm-5.3-flash` — so its send
// keeps the segment, spelled as ai& spells it rather than as the catalog does.
//
// AND IT IS A MULTI-FAMILY PROVIDER, which is the whole reason a row naming six
// vendors exists at all. ai& is not one lab with one model line: its listing
// reaches GLM, DeepSeek, Qwen and Kimi at once, so ONE key buys the same
// families a person would otherwise open four accounts for. The two facts are
// kept apart on purpose — a vendor that served only one family would need no row
// naming vendors at all, because its own Written would be that family.
func TestADirectRouterConnectionServesItsCatalogVendorsUnderItsOwnIds(t *testing.T) {
	dir := crewProfile(t)
	if err := writeProfileValue(dir, keyModelSources, []PersistedSource{
		{ID: "aiand", Written: "aiand", Key: "sk-aiand-crewtest-0123456789ab", Order: 1},
	}); err != nil {
		t.Fatal(err)
	}
	// THE FIXTURE CATALOG IS DELIBERATELY WIDENED HERE AND ONLY HERE. The shared
	// rows carry one model per family for three families, which is enough to keep
	// the routing tests cheap but cannot show a multi-family provider reaching
	// more than one — and a claim that one key spans four labs deserves the four
	// labs in the fixture rather than an inference from three.
	widenCrewCatalog(t,
		catalog.Model{ID: "qwen/qwen3.8-flash", OpenWeights: true, PromptPrice: 2e-7, CompletionPrice: 6e-7,
			IntelligenceIndex: 40.1, CodingIndex: 70.2, AgenticIndex: 49, ArenaElo: 1330,
			ContextLength: 1310720, Parameters: []string{"tools"}},
		catalog.Model{ID: "openai/gpt-oss-120b", OpenWeights: true, PromptPrice: 1e-7, CompletionPrice: 4e-7,
			IntelligenceIndex: 33, CodingIndex: 55, AgenticIndex: 30, ArenaElo: 1200,
			ContextLength: 131072, Parameters: []string{"tools"}},
		catalog.Model{ID: "google/gemma-4-31b-it", OpenWeights: true, PromptPrice: 2e-7, CompletionPrice: 5e-7,
			IntelligenceIndex: 36, CodingIndex: 58, AgenticIndex: 31, ArenaElo: 1240,
			ContextLength: 262144, Parameters: []string{"tools"}},
		// AND THE ONE THAT IS NOT. motif-technologies is on ai&'s listing and in
		// no catalog row, so it can never become a candidate the crew weighs —
		// which is the whole difference between a vendor ai& happens to serve and
		// one the router knows how to price.
		catalog.Model{ID: "motif-technologies/motif-3", OpenWeights: true, PromptPrice: 5e-7, CompletionPrice: 2e-6,
			IntelligenceIndex: 45, CodingIndex: 68, AgenticIndex: 44, ArenaElo: 1300,
			ContextLength: 262144, Parameters: []string{"tools"}},
	)
	// ai&'s own listing publishes its own prices (unit data): a direct route
	// is weighed at them, and is no route at all without them.
	seedOwnPrices(t, dir, "aiand", map[string][3]float64{
		"deepseek-ai/deepseek-v4-flash": {8.246e-8, 1.6492e-7, 1.6492e-8}, "zai-org/glm-5.3-flash": {1.5e-7, 5e-7, 5e-8},
		"moonshotai/kimi-k3": {3e-6, 1.5e-5, 3e-7}, "qwen/qwen3.8-flash": {2e-7, 6e-7, 0},
		"openai/gpt-oss-120b": {1e-7, 4e-7, 0}, "google/gemma-4-31b-it": {2e-7, 5e-7, 0},
	})
	routes := map[string]string{}
	families := map[string]bool{}
	for _, c := range CrewCandidatesAt(dir) {
		for _, r := range c.Routes {
			if r.Provider == "aiand" {
				routes[c.Model.ID] = r.Send
				if vendor, _, ok := strings.Cut(c.Model.ID, "/"); ok {
					families[vendor] = true
				}
			}
		}
	}
	want := map[string]string{
		// Both renames come from the listing the row's comment cites.
		"deepseek/deepseek-v4-flash": "aiand/deepseek-ai/deepseek-v4-flash",
		"z-ai/glm-5.3-flash":         "aiand/zai-org/glm-5.3-flash",
		// And a vendor the catalog and ai& already spell the same way keeps the
		// catalog's segment rather than losing it.
		"moonshotai/kimi-k3":  "aiand/moonshotai/kimi-k3",
		"qwen/qwen3.8-flash":  "aiand/qwen/qwen3.8-flash",
		"openai/gpt-oss-120b": "aiand/openai/gpt-oss-120b",
		// A vendor no OTHER connected provider carries is still reached, because
		// what the crew needs is a CATALOG vendor and google is one. This is the
		// half of the listing that is easy to get backwards.
		"google/gemma-4-31b-it": "aiand/google/gemma-4-31b-it",
	}
	for model, send := range want {
		if routes[model] != send {
			t.Errorf("%s through ai& sends %q, want %q", model, routes[model], send)
		}
	}
	// THE MULTI-FAMILY CLAIM, counted rather than read off the sends above: one
	// connection, four labs. A row that quietly collapsed to a single family would
	// still pass every send assertion while failing this.
	for _, family := range []string{"deepseek", "z-ai", "moonshotai", "qwen"} {
		if !families[family] {
			t.Errorf("ai& reaches no %s model, want a family alongside the other three", family)
		}
	}
	// A vendor it does not carry is still not offered through it, however good
	// the catalog's figures for it are.
	if _, offered := routes["anthropic/claude-opus-5"]; offered {
		t.Error("ai& offers a model from a vendor it does not serve")
	}
	// AND a model the CATALOG does not carry is not offered through it either,
	// however good ai&'s own figures are. Motif 3 is on the listing and in the
	// crew row's absence is the whole story: no catalog row, no candidate.
	if _, offered := routes["motif-technologies/motif-3"]; offered {
		t.Error("ai& offers a model no catalog row names, so the crew cannot weigh it")
	}
}

// OPENCODE GO IS ONE PLAN OVER MANY LABS, and its own API takes bare ids. The
// crew row names the catalog vendors it serves; the send keeps the connection
// prefix and drops the catalog's vendor segment, which is what the provider's
// split then turns into the bare id the plan expects.
func TestOpenCodeGoReachesCatalogVendorsWithBareSends(t *testing.T) {
	provider := CrewProvider{
		ID: "opencode-go", Written: "opencode-go", Kind: crewroute.Plan,
		Serves:  []string{"glm-5.3", "kimi-k3", "deepseek-v4-pro", "grok-4.7"},
		vendors: crewVendors["opencode-go"],
	}
	for _, testCase := range []struct{ model, send string }{
		{"z-ai/glm-5.3", "opencode-go/glm-5.3"},
		{"moonshotai/kimi-k3", "opencode-go/kimi-k3"},
		{"deepseek/deepseek-v4-pro", "opencode-go/deepseek-v4-pro"},
		{"x-ai/grok-4.7", "opencode-go/grok-4.7"},
	} {
		route, ok := provider.route(testCase.model, crewroute.Model{ID: testCase.model}, true)
		if !ok || route.Send != testCase.send || route.Kind != crewroute.Plan {
			t.Errorf("%s routed %+v, found=%t, want %q on the plan", testCase.model, route, ok, testCase.send)
		}
	}
	if route, ok := provider.route("mistralai/mistral-large-4", crewroute.Model{ID: "mistralai/mistral-large-4"}, true); ok {
		t.Errorf("OpenCode Go offered a vendor it does not serve: %+v", route)
	}
}

func TestOpenCodeGoCrewRoutesUseOnlyTheRememberedModelIDs(t *testing.T) {
	dir := crewProfile(t)
	t.Setenv("OPENCODE_API_KEY", "")
	if err := WriteSources(dir, []PersistedSource{{ID: "opencode-go", Written: "opencode-go", Key: "oc_sk_crewtest", Door: "go"}}); err != nil {
		t.Fatal(err)
	}
	widenCrewCatalog(t,
		catalog.Model{ID: "z-ai/glm-5.3", PromptPrice: 1e-6, Parameters: []string{"tools"}},
		catalog.Model{ID: "openai/gpt-6-luna", PromptPrice: 1e-6, Parameters: []string{"tools"}},
	)
	checkRoutes := func(t *testing.T, wantModel, wantSend string) {
		t.Helper()
		found := false
		for _, candidate := range CrewCandidatesAt(dir) {
			for _, route := range candidate.Routes {
				if route.Provider != "opencode-go" {
					continue
				}
				if candidate.Model.ID != wantModel || route.Send != wantSend || route.Kind != crewroute.Plan {
					t.Errorf("unexpected OpenCode Go route for %s: %+v", candidate.Model.ID, route)
					continue
				}
				found = true
			}
		}
		if !found {
			t.Errorf("missing OpenCode Go plan route for %s as %s", wantModel, wantSend)
		}
	}
	t.Run("no listing", func(t *testing.T) {
		checkRoutes(t, "z-ai/glm-5.3", "opencode-go/glm-5.3")
	})
	t.Run("cached listing", func(t *testing.T) {
		service, ok := ResolveSources(dir, "", DefaultBaseURL).ByID("opencode-go")
		if !ok {
			t.Fatal("OpenCode Go is not connected")
		}
		models := []catalog.Model{{ID: "gpt-6-luna"}, {ID: "glm-5.3-20261103"}}
		if err := catalog.Remember(CatalogOptionsFor(service, dir), models); err != nil {
			t.Fatal(err)
		}
		checkRoutes(t, "openai/gpt-6-luna", "opencode-go/gpt-6-luna")
	})
}

// ONE KEY, TWO FAMILIES, TWO SEATS. This is the claim the row above cannot make
// on its own: that a multi-family provider is not merely reachable but USABLE as
// one route, so a single connection can carry a planner and a checker that sit on
// different labs in the same task. A crew that treated ai& as one family would
// have to put both seats on the same model, and the point of the provider is that
// it does not have to.
func TestOneMultiFamilyKeyCarriesSeatsOnDifferentLabs(t *testing.T) {
	dir := crewProfile(t)
	if err := writeProfileValue(dir, keyModelSources, []PersistedSource{
		{ID: "aiand", Written: "aiand", Key: "sk-aiand-crewtest-0123456789ab", Order: 1},
	}); err != nil {
		t.Fatal(err)
	}
	widenCrewCatalog(t, catalog.Model{ID: "qwen/qwen3.8-flash", OpenWeights: true, PromptPrice: 2e-7, CompletionPrice: 6e-7,
		IntelligenceIndex: 40.1, CodingIndex: 70.2, AgenticIndex: 49, ArenaElo: 1330,
		ContextLength: 1310720, Parameters: []string{"tools"}})
	seedOwnPrices(t, dir, "aiand", map[string][3]float64{
		"deepseek-ai/deepseek-v4-flash": {8.246e-8, 1.6492e-7, 1.6492e-8}, "zai-org/glm-5.3-flash": {1.5e-7, 5e-7, 5e-8},
		"moonshotai/kimi-k3": {3e-6, 1.5e-5, 3e-7}, "qwen/qwen3.8-flash": {2e-7, 6e-7, 0},
	})
	decision, err := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: openTask}})
	if err != nil {
		t.Fatal(err)
	}
	seats := map[crewroute.Seat]crewroute.Pick{}
	for _, seat := range crewroute.Seats {
		seats[seat] = decision.Seat(seat)
	}
	// Every seat is answered, and every answer is answered by the one key.
	labelled := map[string][]string{}
	for _, seat := range crewroute.Seats {
		pick := seats[seat]
		if pick.Model == "" {
			t.Fatalf("the %s seat got no model", seat)
		}
		if pick.Provider != "aiand" {
			t.Errorf("the %s seat ran on %q, want the one connected provider", seat, pick.Provider)
		}
		vendor, _, _ := strings.Cut(pick.Model, "/")
		labelled[vendor] = append(labelled[vendor], string(seat))
	}
	// The checker buys the stronger model when the work is open-ended, so the
	// seats genuinely straddle two labs here — which is the behaviour under test,
	// and the reason this is asserted on the SEATS rather than on the catalog.
	if len(labelled) < 2 {
		t.Fatalf("every seat landed on one family (%v), want the crew spanning labs through one key", labelled)
	}
	for family, seats := range labelled {
		t.Logf("ai& served %s to the %s", family, strings.Join(seats, " and "))
	}
}

// widenCrewCatalog adds rows to the catalog for THIS test only and puts the
// previous one back afterwards. It reads the live catalog rather than a literal
// so a row added to the shared fixture is carried along instead of dropped.
func widenCrewCatalog(t *testing.T, extra ...catalog.Model) {
	t.Helper()
	previous := CrewCatalog
	base := previous()
	t.Cleanup(func() { CrewCatalog = previous })
	CrewCatalog = func() []catalog.Model {
		return append(append([]catalog.Model(nil), base...), extra...)
	}
}

func TestMigratingARetiredCrew(t *testing.T) {
	dir := crewProfile(t)
	// A balanced preset applied in the `open` family: all five rows written,
	// the three seat rows exactly the preset's, and the family and pick rows.
	// The ids stay pins: no row says which hand wrote it.
	if err := writeProfileValues(dir, map[string]any{
		KeyTierReflexModel: "mistralai/mistral-nemo", KeyTierLowModel: "deepseek/deepseek-v4-flash-0731",
		KeyTierWorkerModel: "z-ai/glm-5.3-flash", KeyTierHighModel: "moonshotai/kimi-k3", KeyTierMastermindModel: "z-ai/glm-5.3",
		legacyKeyCrewSource: "open", legacyKeyCrewPick: "learn",
	}); err != nil {
		t.Fatal(err)
	}
	line, err := MigrateCrew(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(line, "kept your pins: worker z-ai/glm-5.3-flash, planner z-ai/glm-5.3, checker moonshotai/kimi-k3") || !strings.Contains(line, "allowed models: open") {
		t.Errorf("notice %q", line)
	}
	if got := CrewAllowedAt(dir).String(); got != "open" {
		t.Errorf("the open family became %q", got)
	}
	for _, key := range []string{legacyKeyCrewSource, legacyKeyCrewPick} {
		if _, held := persistedValue(dir, key); held {
			t.Errorf("%s survived the migration", key)
		}
	}
	if pins := CrewPinsAt(dir); len(pins) != 3 {
		t.Errorf("the seat rows are pins %v, want all three kept", pins)
	}
	if got := TierModelAt(dir, ModelTierReflex); got != "mistralai/mistral-nemo" {
		t.Errorf("the reflex row, not a crew seat, moved to %q", got)
	}
	// Once: the second run has nothing to say.
	if again, _ := MigrateCrew(dir); again != "" {
		t.Errorf("a second migration said %q", again)
	}
}

// THE OWNER'S PROFILE: the three seats all hold the id an old preset shipped,
// beside written low and reflex rows. Nothing retired is on it, so nothing
// moves: all three stay pins, every run.
func TestAPresetsIdsAPersonWroteStayPinned(t *testing.T) {
	dir := crewProfile(t)
	if err := writeProfileValues(dir, map[string]any{
		KeyTierReflexModel: "mistralai/mistral-nemo", KeyTierLowModel: "z-ai/glm-5.3-flash",
		KeyTierWorkerModel: "z-ai/glm-5.3-flash", KeyTierHighModel: "z-ai/glm-5.3-flash", KeyTierMastermindModel: "z-ai/glm-5.3-flash",
	}); err != nil {
		t.Fatal(err)
	}
	for run := 0; run < 2; run++ {
		if line, err := MigrateCrew(dir); err != nil || line != "" {
			t.Fatalf("run %d migrated a profile with nothing retired: %q %v", run, line, err)
		}
	}
	for _, seat := range crewroute.Seats {
		if pin, ok := CrewPinAt(dir, seat); !ok || pin.Model != "z-ai/glm-5.3-flash" {
			t.Errorf("the %s is %+v, %v, want its pin kept", seat, pin, ok)
		}
	}
	for _, key := range []string{KeyTierWorkerModel, KeyTierHighModel, KeyTierMastermindModel, KeyTierLowModel, KeyTierReflexModel} {
		if _, held := persistedValue(dir, key); !held {
			t.Errorf("%s was deleted", key)
		}
	}
}

// A CHECKER PINNED ALONE BESIDE A RETIRED WORD IS KEPT, and the line says so;
// migrating again changes nothing.
func TestAPinnedCheckerSurvivesMigration(t *testing.T) {
	dir := crewProfile(t)
	if err := writeProfileValues(dir, map[string]any{KeyTierHighModel: "moonshotai/kimi-k3", legacyKeyCrew: "balanced"}); err != nil {
		t.Fatal(err)
	}
	line, err := MigrateCrew(dir)
	if err != nil || !strings.Contains(line, "kept your pins: checker moonshotai/kimi-k3") {
		t.Fatalf("notice %q %v", line, err)
	}
	if again, _ := MigrateCrew(dir); again != "" {
		t.Errorf("a second migration said %q", again)
	}
	if pin, ok := CrewPinAt(dir, crewroute.Checker); !ok || pin.Model != "moonshotai/kimi-k3" {
		t.Errorf("the checker is %+v, %v", pin, ok)
	}
}

func TestMigrationKeepsAHandWrittenIdAsAPin(t *testing.T) {
	dir := crewProfile(t)
	if err := writeProfileValues(dir, map[string]any{
		KeyTierHighModel: "anthropic/claude-opus-5", KeyTierWorkerModel: "auto", legacyKeyCrew: "frugal",
	}); err != nil {
		t.Fatal(err)
	}
	line, err := MigrateCrew(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(line, "kept your pins: checker anthropic/claude-opus-5") {
		t.Errorf("notice %q", line)
	}
	if pin, ok := CrewPinAt(dir, crewroute.Checker); !ok || pin.Model != "anthropic/claude-opus-5" {
		t.Errorf("the hand-written checker is %+v, %v", pin, ok)
	}
	if _, ok := CrewPinAt(dir, crewroute.Worker); ok {
		t.Error("an `auto` row became a pin")
	}
	if _, held := persistedValue(dir, legacyKeyCrew); held {
		t.Error("the preset word survived")
	}
}

func TestParseCrewPin(t *testing.T) {
	cases := []struct {
		raw   string
		pin   CrewPin
		auto  bool
		fails bool
	}{
		{"", CrewPin{}, true, false},
		{"auto", CrewPin{}, true, false},
		{"moonshotai/kimi-k3", CrewPin{Model: "moonshotai/kimi-k3"}, false, false},
		{"moonshotai/kimi-k3:high@OpenRouter", CrewPin{Model: "moonshotai/kimi-k3:high", Provider: "openrouter"}, false, false},
		{"moonshotai/kimi-k3@", CrewPin{}, false, true},
		{"moonshotai/kimi-k3:hgih", CrewPin{}, false, true},
	}
	for _, tc := range cases {
		pin, auto, err := ParseCrewPin(tc.raw)
		if (err != nil) != tc.fails || auto != tc.auto || (!tc.fails && pin != tc.pin) {
			t.Errorf("ParseCrewPin(%q) = %+v, %v, %v", tc.raw, pin, auto, err)
		}
	}
}

// THE PICKER'S OFFERS ARE EVERY REACHABLE MODEL, and the rule only marks them:
// a model the rule leaves out is still offered, as not allowed.
func TestCrewOffersMarkWhatTheRuleLeavesOut(t *testing.T) {
	dir := crewProfile(t)
	if err := SetCrewAllowed(dir, "open"); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{}
	for _, offer := range CrewOffersAt(dir) {
		if len(offer.Routes) == 0 {
			t.Errorf("%s was offered with no route", offer.Model.ID)
		}
		allowed[offer.Model.ID] = offer.Allowed
	}
	if got, ok := allowed["anthropic/claude-opus-5"]; !ok || got {
		t.Fatalf("a closed model under `open` reads offered=%v allowed=%v", ok, got)
	}
	if !allowed["moonshotai/kimi-k3"] {
		t.Fatal("an open model under `open` is not allowed")
	}
	if _, ok := allowed["vendor/unpriced"]; ok {
		t.Fatal("an unpriced row was offered")
	}
}

// UNDO PUTS THE ROWS BACK, absent ones included, in one write.
func TestCrewStateRestoresTheRows(t *testing.T) {
	dir := crewProfile(t)
	before := CrewStateAt(dir)
	if err := SetCrewPin(dir, crewroute.Checker, "moonshotai/kimi-k3"); err != nil {
		t.Fatal(err)
	}
	if err := SetCrewCap(dir, "5"); err != nil {
		t.Fatal(err)
	}
	if err := SetCrewAllowedRule(dir, crewroute.Allowed{Base: crewroute.BaseOpen}); err != nil {
		t.Fatal(err)
	}
	if err := RestoreCrewState(dir, before); err != nil {
		t.Fatal(err)
	}
	if _, ok := CrewPinAt(dir, crewroute.Checker); ok {
		t.Fatal("the restored profile still pins the checker")
	}
	if CrewCapAt(dir) != 0 || CrewAllowedAt(dir).String() != "all" {
		t.Fatalf("restored cap %v rule %q", CrewCapAt(dir), CrewAllowedAt(dir).String())
	}
	if _, held := persistedValue(dir, KeyCrewCap); held {
		t.Fatal("an absent row came back as a written one")
	}
}

// A PROVIDER TURNED OFF IS A ROUTE TAKEN AWAY, in a row of its own: the router
// never picks through it, the offers mark a model only it reached as not
// allowed, the last provider on cannot be turned off, a pin naming it is
// refused, and the undo puts the row back with the others.
func TestCrewProvidersTurnedOff(t *testing.T) {
	dir := crewProfile(t)
	if err := writeProfileValue(dir, keyModelSources, []PersistedSource{{ID: "z-ai", Written: "z-ai", Key: "zai-key-0123456789", Door: "coding-plan", Order: 1}}); err != nil {
		t.Fatal(err)
	}
	before := CrewStateAt(dir)
	for _, p := range CrewProvidersAt(dir) {
		if !p.On {
			t.Fatalf("a connection nobody turned off reads off: %+v", p)
		}
	}
	if err := SetCrewProviderOn(dir, "z-ai", false); err != nil {
		t.Fatal(err)
	}
	if got := CrewProvidersOffAt(dir); !got["z-ai"] || len(got) != 1 {
		t.Fatalf("the row reads %v", got)
	}
	if rule := CrewAllowedAt(dir).String(); rule != "all" {
		t.Fatalf("turning a provider off wrote the allowed rule: %q", rule)
	}
	for _, c := range CrewCandidatesAt(dir) {
		for _, r := range c.Routes {
			if r.Provider == "z-ai" {
				t.Fatalf("%s is still routed through a provider that is off", c.Model.ID)
			}
		}
	}
	d, err := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: fixTask}})
	if err != nil {
		t.Fatal(err)
	}
	if w := d.Seat(crewroute.Worker); w.Provider != "openrouter" {
		t.Fatalf("the worker rode %s with z-ai off", w.Provider)
	}
	if err := SetCrewPin(dir, crewroute.Worker, "z-ai/glm-5.3-flash@z-ai"); err == nil || !strings.Contains(err.Error(), "turned off") {
		t.Fatalf("a pin through a provider that is off: %v", err)
	}
	// THE LAST ONE ON STAYS ON.
	if err := SetCrewProviderOn(dir, "openrouter", false); !errors.Is(err, ErrCrewLastProvider) {
		t.Fatalf("turning off the last provider on: %v", err)
	}
	if err := SetCrewProviderOn(dir, "nobody", false); err == nil {
		t.Fatal("a provider that is not connected was turned off")
	}
	// The flagship is absent from the shared listing, so its plan-only offer
	// stays visible but cannot be served with the direct provider turned off.
	foundFlagship := false
	for _, offer := range CrewOffersAt(dir) {
		if offer.Model.ID == "z-ai/glm-5.4" {
			foundFlagship = true
			if offer.Served || offer.Allowed {
				t.Error("the plan-only flagship stayed available with its provider off")
			}
			continue
		}
		if !offer.Served {
			t.Errorf("%s reads unserved while openrouter is on", offer.Model.ID)
		}
	}
	if !foundFlagship {
		t.Error("the plan-only flagship disappeared when its provider was turned off")
	}
	if err := RestoreCrewState(dir, before); err != nil {
		t.Fatal(err)
	}
	if _, held := persistedValue(dir, KeyCrewProvidersOff); held {
		t.Fatal("undo left the providers row written")
	}
	// TURNING THE LAST ONE BACK ON REMOVES THE ROW rather than writing an empty list.
	if err := SetCrewProviderOn(dir, "z-ai", false); err != nil {
		t.Fatal(err)
	}
	if err := SetCrewProviderOn(dir, "z-ai", true); err != nil {
		t.Fatal(err)
	}
	if _, held := persistedValue(dir, KeyCrewProvidersOff); held {
		t.Fatal("every provider on left the row written")
	}
}

// THE GUARD IS ON ROUTING, NOT ON COUNTING: a custom endpoint left on alone
// routes no seat, so turning OpenRouter off beside it is refused — unless
// every seat is pinned to a provider still on.
func TestCrewProvidersKeepOneThatRoutes(t *testing.T) {
	dir := crewProfile(t)
	custom := PrepareCustomSource(dir, "http://127.0.0.1:9001/v1", "my-vllm")
	custom.Key, custom.Order = "sk-my-vllm-0123456789", 1
	if err := WriteSources(dir, []PersistedSource{custom}); err != nil {
		t.Fatal(err)
	}
	if err := SetCrewProviderOn(dir, "openrouter", false); !errors.Is(err, ErrCrewNoRoutableProvider) {
		t.Fatalf("turning off the one provider that routes beside a custom endpoint: %v", err)
	}
	for _, seat := range crewroute.Seats {
		if err := SetCrewPin(dir, seat, "my-vllm/qwen-coder"); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetCrewProviderOn(dir, "openrouter", false); err != nil {
		t.Fatalf("every seat pinned to the custom endpoint, and still refused: %v", err)
	}
}

// A PIN'S THINKING LEVEL RIDES ITS SEND. A seat pinned to `moonshotai/kimi-k3:high`
// is asked at high on every task, the way the same id given as --plan-model
// always was: the level is the person's, and the catalog listing the model
// without it is not a reason to send it without it.
func TestAPinnedThinkingLevelIsSentWithThePin(t *testing.T) {
	dir := crewProfile(t)
	if err := SetCrewPin(dir, crewroute.Planner, "moonshotai/kimi-k3:high"); err != nil {
		t.Fatal(err)
	}
	seats, err := ResolveSeats(dir, SeatFlags{}, CrewAsk{Task: crewroute.Task{Text: fixTask},
		Pins: map[crewroute.Seat]CrewPin{crewroute.Checker: {Model: "z-ai/glm-5.3-flash:low"}}})
	if err != nil {
		t.Fatal(err)
	}
	if seats.Plan.Source != SeatPinned || seats.Plan.Model != "moonshotai/kimi-k3:high" {
		t.Errorf("planner %+v, want the profile pin sent at its level", seats.Plan)
	}
	if seats.Check.Source != SeatPinned || seats.Check.Model != "z-ai/glm-5.3-flash:low" {
		t.Errorf("checker %+v, want the one-task pin sent at its level", seats.Check)
	}
	if send := seats.Crew.Seat(crewroute.Planner).Send; send != "moonshotai/kimi-k3:high" {
		t.Errorf("the decision sends the planner as %q", send)
	}
}

// `auto` IN THE REFLEX OR SMALL-WORK ROW reads as an unwritten row — which
// now follows the conversation, since neither row ships a model: it is never
// sent to a provider as a model id, and the migration takes the row away. A row a person
// cleared on purpose (empty) is theirs and stays.
func TestAutoInAHelperRowReadsTheDefaultAndMigrates(t *testing.T) {
	dir := crewProfile(t)
	if err := writeProfileValues(dir, map[string]any{KeyTierLowModel: "auto", KeyTierReflexModel: "AUTO"}); err != nil {
		t.Fatal(err)
	}
	for _, tier := range []string{ModelTierLow, ModelTierReflex} {
		if got := TierModelAt(dir, tier); strings.EqualFold(got, "auto") {
			t.Errorf("before migration the %s row reads %q", tier, got)
		}
	}
	if line, err := MigrateCrew(dir); err != nil || line == "" {
		t.Fatalf("migration said %q %v", line, err)
	}
	for _, key := range []string{KeyTierLowModel, KeyTierReflexModel} {
		if _, held := persistedValue(dir, key); held {
			t.Errorf("%s still holds auto after the migration", key)
		}
	}
	if again, _ := MigrateCrew(dir); again != "" {
		t.Errorf("a second migration said %q", again)
	}
	cleared := crewProfile(t)
	if err := writeProfileValues(cleared, map[string]any{KeyTierLowModel: ""}); err != nil {
		t.Fatal(err)
	}
	if line, _ := MigrateCrew(cleared); line != "" {
		t.Errorf("a cleared small-work row was migrated: %q", line)
	}
	if _, held := persistedValue(cleared, KeyTierLowModel); !held {
		t.Error("a cleared small-work row was deleted")
	}
}

// A PRICE OF NOTHING IS A PRICE: a free pool, and a call sent through a
// subscription plan or a model on this machine, bills nothing per token and is
// priced at nothing — known — while a model the catalog has no price for stays
// unknown. The spend guard stops only the unknown at a dollar line.
func TestACallThatBillsNothingIsPricedAtNothing(t *testing.T) {
	dir := crewProfile(t)
	if err := writeProfileValue(dir, keyModelSources, []PersistedSource{{ID: "z-ai", Written: "z-ai", Key: "zai-key-0123456789", Door: "coding-plan", Order: 1}}); err != nil {
		t.Fatal(err)
	}
	if prompt, completion, _, ok := CrewCallPrice("z-ai/glm-5.3-flash:free"); !ok || prompt != 0 || completion != 0 {
		t.Errorf("a free pool is priced %v/%v, known %v — want nothing, known", prompt, completion, ok)
	}
	price := CrewCallPriceAt(dir)
	if prompt, completion, _, ok := price("z-ai/glm-5.3-flash"); !ok || prompt != 0 || completion != 0 {
		t.Errorf("a call through the coding plan is priced %v/%v, known %v — want nothing, known", prompt, completion, ok)
	}
	if prompt, _, _, ok := price("moonshotai/kimi-k3"); !ok || prompt <= 0 {
		t.Errorf("a metered catalog model is priced %v, known %v", prompt, ok)
	}
	if _, _, _, ok := price("vendor/nobody-prices-this"); ok {
		t.Error("a model nobody prices reads as known")
	}
}

func TestZAICodingPlanSeatsItsFlagship(t *testing.T) {
	dir := crewProfile(t)
	if err := WriteAPIKey(dir, ""); err != nil {
		t.Fatal(err)
	}
	row := PersistedSource{ID: "z-ai", Written: "z-ai-direct", Key: "fixture", Door: "coding-plan"}
	if err := persistConnectedSource(dir, row); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, allowed, pinned, wanted string
		effort                        crewroute.Effort
	}{
		{name: "flagship without a router listing", wanted: "z-ai-direct/glm-5.4"},
		{name: "cheap uses Flash for every seat", effort: crewroute.EffortCheap, wanted: "z-ai-direct/glm-5.3-flash"},
		{name: "allowed models exclude the flagship", allowed: "all -glm-5.4", wanted: "z-ai-direct/glm-5.3-flash"},
		{name: "explicit coding seat", pinned: "z-ai-direct/glm-5.3", wanted: "z-ai-direct/glm-5.3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := SetCrewAllowed(dir, tc.allowed); err != nil {
				t.Fatal(err)
			}
			d, err := RouteCrew(dir, CrewAsk{Task: crewroute.Task{Text: fixTask}, Effort: tc.effort, Sends: map[crewroute.Seat]string{crewroute.Worker: tc.pinned}})
			if err != nil {
				t.Fatal(err)
			}
			for _, seat := range crewroute.Seats {
				want := tc.wanted
				if tc.pinned != "" && seat != crewroute.Worker {
					want = "z-ai-direct/glm-5.4"
				}
				if pick := d.Seat(seat); pick.Send != want || pick.Kind != crewroute.Plan {
					t.Errorf("%s sent %q on %s, want %q on the plan", seat, pick.Send, pick.Kind, want)
				}
			}
			if tc.allowed == "" && tc.pinned == "" && tc.effort == "" {
				for _, tier := range []string{ModelTierHigh, ModelTierMastermind, ModelTierWorker} {
					if got := TierModelAt(dir, tier); got != tc.wanted {
						t.Errorf("%s model = %q, want %q", tier, got, tc.wanted)
					}
				}
			}
		})
	}
	if err := writeProfileValue(dir, KeyTaskModelsMode, TaskModelsModeDefault); err != nil {
		t.Fatal(err)
	}
	seats, err := ResolveSeats(dir, SeatFlags{}, CrewAsk{Task: crewroute.Task{Text: fixTask}, Effort: crewroute.EffortCheap})
	if err != nil {
		t.Fatal(err)
	}
	for _, seat := range []Seat{seats.Work, seats.Plan, seats.Check} {
		if seat.Model != "z-ai-direct/glm-5.3-flash" {
			t.Errorf("%s defaults to %q under --cheap, want Flash", seat.Role, seat.Model)
		}
	}
}
