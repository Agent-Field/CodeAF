package config

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/crewroute"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/modelsource/sourcestub"
	"github.com/Agent-Field/codeaf/internal/roles"
)

// A MODEL'S OWN TAG IS PART OF ITS NAME (#3002). Ollama reports every model as
// `name:tag`, and the tier gate used to read the tag as a thinking level, so
// `flint:latest` could not be chosen for any role. Both doors that write a model
// (a tier row and a crew pin) take it, a fresh read of the profile returns the
// identical string, and the roles ladder resolves it with no level.
func TestCrewAndTierKeepOllamaModelTags(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := crewProfile(t)
	t.Setenv("CODEAF_HOME", dir)
	server := sourcestub.New("flint:latest", "qwen3:8b")
	t.Cleanup(server.Close)
	ollama := vendoredSource(t, "ollama")
	ollama.Address = server.URL()
	outcome, err := ConnectService(context.Background(), dir, PersistedSource{
		ID: "ollama", Written: "ollama", Order: 1,
	}, ollama, nil)
	if err != nil || outcome.Kind != modelsource.OutcomeConnected || !slices.Contains(outcome.ModelIDs, "flint:latest") {
		t.Fatalf("Ollama listing = %+v, %v", outcome, err)
	}

	for _, id := range []string{"flint:latest", "ollama/flint:latest", "qwen3:8b"} {
		t.Run(id, func(t *testing.T) {
			if pin, auto, err := ParseCrewPin(id); err != nil || auto || pin.String() != id {
				t.Errorf("ParseCrewPin(%q) = %q, auto=%v, err=%v", id, pin.String(), auto, err)
			}
			if err := writeTierModel(dir, ModelTierReflex, id); err != nil {
				t.Errorf("writeTierModel(%q): %v", id, err)
			} else {
				if got := TierModelAt(dir, ModelTierReflex); got != id {
					t.Errorf("fresh reflex read = %q, want %q", got, id)
				}
				if got := rawCrewRow(t, dir, KeyTierReflexModel); got != id {
					t.Errorf("stored reflex row = %q, want %q", got, id)
				}
			}
			if err := SetCrewPin(dir, crewroute.Worker, id); err != nil {
				t.Errorf("SetCrewPin(%q): %v", id, err)
			} else {
				if got, ok := CrewPinAt(dir, crewroute.Worker); !ok || got.String() != id {
					t.Errorf("fresh worker pin read = %q, found=%v, want %q", got.String(), ok, id)
				}
				if got := rawCrewRow(t, dir, KeyTierWorkerModel); got != id {
					t.Errorf("stored worker row = %q, want %q", got, id)
				}
			}
			if t.Failed() {
				return
			}
			src := func(key string) (string, bool) {
				if key == "tiers.reflex" {
					return TierModelAt(dir, ModelTierReflex), true
				}
				return "", false
			}
			call, err := roles.ResolveCall(src, roles.RoleReflex, "session-model")
			if err != nil || call.Model != id || call.Effort != "" {
				t.Fatalf("reflex call = %+v, %v, want %q with no effort", call, err, id)
			}
			if id == "ollama/flint:latest" {
				cfg := ClientConfigFor(ResolveSources(dir, "", DefaultBaseURL), call.Model)
				if cfg.SourceID != "ollama" || cfg.Model != "flint:latest" || cfg.Effort != "" {
					t.Errorf("client model = %q, source = %q, effort = %q", cfg.Model, cfg.SourceID, cfg.Effort)
				}
			}
		})
	}
}

// THE GATE STILL CATCHES A MISTYPED LEVEL (#3002). Real levels still split into
// model and level; a suffix that reads as a level but is not one (`off`, `max`,
// `mid`, `hgih`) is refused with today's sentence; a model's own tag or a route
// suffix passes.
func TestTierValueDistinguishesModelTagsFromThinkingLevels(t *testing.T) {
	for _, inflection := range []string{"low", "Low", "medium", "MEDIUM", "high", "HiGh"} {
		value := "moonshotai/kimi-k3:" + inflection
		if err := ValidateTierValue(value); err != nil {
			t.Errorf("ValidateTierValue(%q): %v", value, err)
		}
		if model, level := roles.SplitEffort(value); model != "moonshotai/kimi-k3" || level != strings.ToLower(inflection) {
			t.Errorf("SplitEffort(%q) = %q, %q", value, model, level)
		}
	}
	for _, suffix := range []string{
		"latest", "8b", "70b", "q4_K_M", "instruct", "8b-instruct-q4_K_M", "cloud",
		"free", "nitro", "thinking", "floor", "online", "exacto", "e4b", "v0.3",
	} {
		if err := ValidateTierValue("vendor/model:" + suffix); err != nil {
			t.Errorf("model suffix %q: %v", suffix, err)
		}
	}
	for _, suffix := range []string{
		"off", "none", "minimal", "mid", "med", "max", "xhigh", "ultra", "auto",
		"hgih", "hig", "lw", "meduim", "loow", "mEdIUmM", "hagh",
		"of", "ofg", "oof", "ff", "offf",
	} {
		want := fmt.Sprintf("%q is not a thinking level. Add `low`, `medium`, `high` to a model id, or leave the level off", strings.ToLower(suffix))
		if err := ValidateTierValue("vendor/model:" + suffix); err == nil || err.Error() != want {
			t.Errorf("thinking suffix %q: %v, want %q", suffix, err, want)
		}
	}
	for _, value := range []string{"flint:", "flint: "} {
		const want = "\"\" is not a thinking level. Add `low`, `medium`, `high` to a model id, or leave the level off"
		if err := ValidateTierValue(value); err == nil || err.Error() != want {
			t.Errorf("ValidateTierValue(%q): %v, want %q", value, err, want)
		}
	}
}
