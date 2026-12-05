package config

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/crewroute"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/modelsource/sourcestub"
	"github.com/Agent-Field/codeaf/internal/roles"
)

func tagProfile(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := crewProfile(t)
	t.Setenv("CODEAF_HOME", dir)
	return dir
}

func tagListing(t *testing.T, dir string, ids ...string) (catalog.Options, []catalog.Model) {
	t.Helper()
	stub := sourcestub.New(ids...)
	t.Cleanup(stub.Close)
	source := vendoredSource(t, "ollama")
	source.Address = stub.URL()
	outcome, err := ConnectService(context.Background(), dir, PersistedSource{
		ID: "ollama", Written: "ollama", Order: 1,
	}, source, nil)
	if err != nil || outcome.Kind != modelsource.OutcomeConnected || !outcome.Listed {
		t.Fatalf("Ollama connection = %+v, %v", outcome, err)
	}
	service, ok := ResolveSources(dir, APIKeyAt(dir), DefaultBaseURL).ByID("ollama")
	if !ok || service.Key != "" {
		t.Fatalf("expected a keyless Ollama connection, found=%v", ok)
	}
	models := make([]catalog.Model, 0, len(outcome.ModelIDs))
	for _, id := range outcome.ModelIDs {
		models = append(models, catalog.Model{ID: id})
	}
	return CatalogOptionsFor(service, dir), models
}

func rememberTagListing(t *testing.T, options catalog.Options, models []catalog.Model) {
	t.Helper()
	if err := catalog.Remember(options, models); err != nil {
		t.Fatal(err)
	}
}

func tagRefusal(suffix string) string {
	return fmt.Sprintf("%q is not a thinking level. Add `low`, `medium`, `high` to a model id, or leave the level off", suffix)
}

func checkTagRefusal(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func assertTagRow(t *testing.T, dir, key, want string) {
	t.Helper()
	if got := rawCrewRow(t, dir, key); got != want {
		t.Errorf("stored %s = %q, want %q", key, got, want)
	}
}

// C1 covers both ways a tagged model is chosen and the wire model on a fresh
// read. C2 through C4 exercise the same doors to catch a widened gate.
func TestCrewAndTierKeepOllamaModelTags(t *testing.T) {
	t.Run("C1", func(t *testing.T) {
		dir := tagProfile(t)
		if err := WriteAPIKey(dir, ""); err != nil {
			t.Fatal(err)
		}
		options, models := tagListing(t, dir, "flint:latest", "qwen3:8b", "hf.co/user/repo:Q4_K_M")
		rememberTagListing(t, options, models)
		for _, bare := range []string{"flint:latest", "qwen3:8b", "hf.co/user/repo:Q4_K_M"} {
			t.Run(bare, func(t *testing.T) {
				id := "ollama/" + bare
				for _, tier := range []string{ModelTierReflex, ModelTierLow} {
					if err := writeTierModel(dir, tier, id); err != nil {
						t.Errorf("write %s: %v", tier, err)
						continue
					}
					assertTagRow(t, dir, tierKeyFor(tier), id)
					if got := TierModelAt(dir, tier); got != id {
						t.Errorf("fresh %s tier = %q, want %q", tier, got, id)
					}
				}
				for _, seat := range crewroute.Seats {
					if err := SetCrewPin(dir, seat, id); err != nil {
						t.Errorf("pin %s: %v", seat, err)
						continue
					}
					assertTagRow(t, dir, CrewSeatKey(seat), id)
					if pin, ok := CrewPinAt(dir, seat); !ok || pin.String() != id {
						t.Errorf("fresh %s pin = %+v, present=%v", seat, pin, ok)
					}
				}
				if t.Failed() {
					return
				}
				call, err := roles.ResolveCall(func(key string) (string, bool) {
					if key == "tiers.reflex" {
						return TierModelAt(dir, ModelTierReflex), true
					}
					return "", false
				}, roles.RoleReflex, "session-model")
				if err != nil || call.Model != id || call.Effort != "" {
					t.Fatalf("reflex call = %+v, %v; want %q without effort", call, err, id)
				}
				cfg := ClientConfigFor(ResolveSources(dir, APIKeyAt(dir), DefaultBaseURL), call.Model)
				if cfg.SourceID != "ollama" || cfg.Model != bare || cfg.Effort != "" {
					t.Errorf("wire source = %q, model = %q, effort = %q", cfg.SourceID, cfg.Model, cfg.Effort)
				}
				assertTaskTagPins(t, dir, id, id, nil)
				assertTaskTagPins(t, dir, bare, id, nil)
			})
		}
		const id = "ollama/flint:latest"
		if err := SetCrewPin(dir, crewroute.Worker, id+"@ollama"); err != nil {
			t.Errorf("pin on its provider: %v", err)
		} else {
			assertTagRow(t, dir, CrewSeatKey(crewroute.Worker), id)
			assertTagRow(t, dir, crewRouteKey(crewroute.Worker), id+"@ollama")
		}
		checkTagRefusal(t, SetCrewPin(dir, crewroute.Worker, id+"@openrouter"), tagRefusal("latest"))
		if err := writeTierModel(dir, ModelTierReflex, "OLLAMA/flint:latest"); err != nil {
			t.Errorf("case-insensitive prefix: %v", err)
		}
		if err := os.Remove(catalog.CacheFile(options)); err != nil {
			t.Fatal(err)
		}
		if pin, ok := CrewPinAt(dir, crewroute.Worker); !ok || pin.String() != id+"@ollama" {
			t.Errorf("pin after clearing listing = %+v, present=%v", pin, ok)
		}
		if t.Failed() {
			return
		}
		// The last selection must still read after restarting without a listing.
		assertTaskTagPinsRead(t, dir, "ollama/hf.co/user/repo:Q4_K_M", false)
		assertTaskTagPins(t, dir, "flint:latest", id, func(model, provider string) (string, bool) {
			return id, model == id && provider == "ollama"
		})
		change := TaskModelsChange{One: &CrewPin{Model: id, Provider: "ollama"}, Served: func(string, string) (string, bool) {
			return "ollama/FLINT:latest", true
		}}
		checkTagRefusal(t, ApplyTaskModels(context.Background(), dir, change), "the one model: "+tagRefusal("latest"))
	})
	t.Run("C2", func(t *testing.T) {
		dir := tagProfile(t)
		const qualified = "ollama/flint:latest"
		assertTagWritesRefused(t, dir, qualified, CrewPin{Model: qualified}, "latest")
		options, models := tagListing(t, dir, "flint:latest", "qwen3:8b")
		assertTagWritesRefused(t, dir, qualified, CrewPin{Model: qualified, Provider: "ollama"}, "latest")
		rememberTagListing(t, options, models)
		for _, id := range []string{"ollama/nothere:latest", "ollama/FLINT:latest", "flint:latest", "flint:latest@ollama"} {
			t.Run(id, func(t *testing.T) {
				suffix := "latest"
				if id == "flint:latest@ollama" {
					suffix = "latest@ollama"
				}
				assertTagWritesRefused(t, dir, id, CrewPin{Model: id}, suffix)
			})
		}
	})
	t.Run("C3", assertOpenRouterTagDoors)
	t.Run("C4", func(t *testing.T) {
		dir := tagProfile(t)
		suffixes := []string{"medum", "hgih", "of", "loow", "hagh", "off", "max", "none", "xhigh", "mid", "med", "minimal", "ultra", "auto", ""}
		var listed []string
		for _, suffix := range suffixes {
			listed = append(listed, "flint:"+suffix)
		}
		options, models := tagListing(t, dir, listed...)
		rememberTagListing(t, options, models)
		for _, suffix := range suffixes {
			for _, base := range []string{"flint", "ollama/flint"} {
				id := base + ":" + suffix
				t.Run(id, func(t *testing.T) {
					assertTagWritesRefused(t, dir, id, CrewPin{Model: id}, suffix)
				})
			}
		}
		for _, model := range []string{"vendor/model", "ollama/flint:latest"} {
			id := model + ":high"
			if got, effort := roles.SplitEffort(id); got != model || effort != "high" {
				t.Errorf("SplitEffort(%q) = %q, %q", id, got, effort)
			}
			if err := ValidateTierValue(id); err != nil {
				t.Errorf("ValidateTierValue(%q): %v", id, err)
			}
			if pin, _, err := ParseCrewPin(id); err != nil || pin.Model != id {
				t.Errorf("ParseCrewPin(%q) = %+v, %v", id, pin, err)
			}
		}
		rows := []TaskModelRow{
			{Model: crewroute.Model{ID: "vendor/model-0731"}, Provider: "openrouter"},
			{Model: crewroute.Model{ID: "vendor/model"}, Provider: "openrouter"},
		}
		pin, err := taskModelsPin(dir, rows, CrewProvidersAt(dir), nil, CrewPin{Model: "vendor/model"}, "the one model")
		if err != nil || pin.Model != "vendor/model-0731" {
			t.Errorf("unsuffixed row = %+v, %v; want the first row in the lineage", pin, err)
		}
	})
}

func assertTaskTagPins(t *testing.T, dir, input, id string, served func(string, string) (string, bool)) {
	t.Helper()
	ref := &CrewPin{Model: input, Provider: "ollama"}
	if err := ApplyTaskModels(context.Background(), dir, TaskModelsChange{
		Mode: modePtr(crewroute.ModeOne), One: ref, AuxiliarySet: true, Auxiliary: ref,
		Pins:     map[crewroute.Seat]*CrewPin{crewroute.Worker: ref, crewroute.Planner: ref, crewroute.Checker: ref},
		RolePins: map[roles.Role]*CrewPin{roles.RoleInsight: ref},
		Served:   served,
	}); err != nil {
		t.Errorf("desktop selection of %q: %v", input, err)
		return
	}
	assertTagRow(t, dir, KeyTaskModelsOne, id+"@ollama")
	for _, seat := range crewroute.Seats {
		assertTagRow(t, dir, CrewSeatKey(seat), id)
		assertTagRow(t, dir, crewRouteKey(seat), id+"@ollama")
		if pin, ok := CrewPinAt(dir, seat); !ok || pin.Model != id || pin.Provider != "ollama" {
			t.Errorf("desktop %s pin = %+v, present=%v", seat, pin, ok)
		}
	}
	assertTagRow(t, dir, KeyTierLowModel, id)
	assertTagRow(t, dir, KeyModelRoles, string(roles.RoleInsight)+":"+id)
	assertTaskTagPinsRead(t, dir, id, true)
}

func assertTaskTagPinsRead(t *testing.T, dir, id string, includedCrew bool) {
	t.Helper()
	for _, read := range []struct {
		name string
		pin  func() (CrewPin, bool)
	}{
		{"One model", func() (CrewPin, bool) { return TaskOneModelAt(dir) }},
		{"Auxiliary", func() (CrewPin, bool) { return TaskAuxiliaryPinAt(dir) }},
		{"Insight", func() (CrewPin, bool) {
			pin, ok := insightPinsAt(dir, CrewProvidersAt(dir))[roles.RoleInsight]
			return pin, ok
		}},
	} {
		if pin, ok := read.pin(); !ok || pin.Model != id || pin.Provider != "ollama" {
			t.Errorf("fresh %s pin = %+v, present=%v; want %q on Ollama", read.name, pin, ok, id)
		}
	}
	if !includedCrew {
		for _, seat := range []crewroute.Seat{crewroute.Checker, crewroute.Planner} {
			if pin, ok := CrewPinAt(dir, seat); !ok || pin.Model != id || pin.Provider != "ollama" {
				t.Errorf("cold-cache %s pin = %+v, present=%v", seat, pin, ok)
			}
		}
	}
}

func assertTagWritesRefused(t *testing.T, dir, input string, ref CrewPin, suffix string) {
	t.Helper()
	before := tagProfileBytes(t, dir)
	checkTagRefusal(t, writeTierModel(dir, ModelTierReflex, input), tagRefusal(suffix))
	crewSuffix := suffix
	if input == "flint:latest@ollama" {
		crewSuffix = "latest"
	}
	checkTagRefusal(t, SetCrewPin(dir, crewroute.Worker, input), tagRefusal(crewSuffix))
	checkTagRefusal(t, ApplyTaskModels(context.Background(), dir, TaskModelsChange{One: &ref}), "the one model: "+tagRefusal(suffix))
	if !bytes.Equal(before, tagProfileBytes(t, dir)) {
		t.Errorf("refusing %q changed the profile", input)
	}
}

func tagProfileBytes(t *testing.T, dir string) []byte {
	t.Helper()
	raw, err := os.ReadFile(BudgetConfigPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// C3 preserves the existing route-suffix behavior even when catalog lineage
// can find a priced base for the suffix that the write gate refused.
func assertOpenRouterTagDoors(t *testing.T) {
	for _, fixture := range []string{"no exact row", "priced", "unknown price"} {
		for _, suffix := range []string{"nitro", "free", "floor"} {
			for _, prefix := range []string{"", "openrouter/"} {
				id := prefix + "vendor/model:" + suffix
				t.Run(fixture+"/"+id, func(t *testing.T) {
					dir := tagProfile(t)
					base := catalog.Model{ID: "vendor/model", PromptPrice: 1e-6, CompletionPrice: 2e-6, Parameters: []string{"tools"}}
					exact := base
					exact.ID = "vendor/model:" + suffix
					exact.PriceUnknown = fixture == "unknown price"
					if fixture == "no exact row" {
						widenCrewCatalog(t, base)
					} else {
						widenCrewCatalog(t, base, exact)
					}
					providers := CrewProvidersAt(dir)
					ctx := context.Background()
					ref := &CrewPin{Model: id}
					before := tagProfileBytes(t, dir)
					for _, door := range []struct {
						name, prefix string
						write        func() error
					}{
						{"ValidateTierValue", "", func() error { return ValidateTierValue(id) }},
						{"ValidateTierValueAt", "", func() error { return ValidateTierValueAt(dir, id) }},
						{"writeTierModel", "", func() error { return writeTierModel(dir, ModelTierReflex, id) }},
						{"taskModelsPin", "the one model: ", func() error {
							rows, err := TaskModelRowsAt(ctx, dir)
							if err != nil {
								return err
							}
							_, err = taskModelsPin(dir, rows, providers, nil, *ref, "the one model")
							return err
						}},
						{"One model", "the one model: ", func() error {
							return ApplyTaskModels(ctx, dir, TaskModelsChange{One: ref})
						}},
						{"seat pin", "the worker pin: ", func() error {
							return ApplyTaskModels(ctx, dir, TaskModelsChange{Pins: map[crewroute.Seat]*CrewPin{crewroute.Worker: ref}})
						}},
						{"Auxiliary", "the auxiliary pin: ", func() error {
							return ApplyTaskModels(ctx, dir, TaskModelsChange{AuxiliarySet: true, Auxiliary: ref})
						}},
						{"Insight", "the insight pin: ", func() error {
							return ApplyTaskModels(ctx, dir, TaskModelsChange{RolePins: map[roles.Role]*CrewPin{roles.RoleInsight: ref}})
						}},
					} {
						t.Run(door.name, func(t *testing.T) {
							checkTagRefusal(t, door.write(), door.prefix+tagRefusal(suffix))
							if !bytes.Equal(before, tagProfileBytes(t, dir)) {
								t.Error("refusal changed the profile")
							}
						})
					}
					for _, key := range []string{KeyTierReflexModel, KeyTierLowModel, KeyTierWorkerModel, KeyTierHighModel, KeyTierMastermindModel} {
						t.Run("settings "+key, func(t *testing.T) {
							row, ok := registry(t, dir).Row(key)
							if !ok {
								t.Fatalf("no settings row %s", key)
							}
							before := tagProfileBytes(t, dir)
							err := row.Apply(id)
							if suffix == "free" && slices.Contains([]string{KeyTierWorkerModel, KeyTierHighModel, KeyTierMastermindModel}, key) {
								if err != nil {
									t.Fatal(err)
								}
								assertTagRow(t, dir, key, id)
							} else {
								checkTagRefusal(t, err, tagRefusal(suffix))
								if !bytes.Equal(before, tagProfileBytes(t, dir)) {
									t.Error("refusal changed the profile")
								}
							}
						})
					}
					for _, door := range []struct {
						name string
						read func(string) (CrewPin, bool, error)
					}{
						{"ParseCrewPin", ParseCrewPin},
						{"ParseCrewPinAt", func(input string) (CrewPin, bool, error) {
							return ParseCrewPinAt(dir, input)
						}},
					} {
						t.Run(door.name, func(t *testing.T) {
							pin, auto, err := door.read(id)
							if suffix != "free" {
								checkTagRefusal(t, err, tagRefusal(suffix))
							} else if err != nil || auto || pin.Model != id || resolveCrewPin(pin, providers).Send != id {
								t.Errorf("parsed pin = %+v, auto=%v, error=%v, send=%q", pin, auto, err, resolveCrewPin(pin, providers).Send)
							}
						})
					}
					t.Run("SetCrewPin", func(t *testing.T) {
						before := tagProfileBytes(t, dir)
						err := SetCrewPin(dir, crewroute.Worker, id)
						if suffix != "free" {
							checkTagRefusal(t, err, tagRefusal(suffix))
							if !bytes.Equal(before, tagProfileBytes(t, dir)) {
								t.Error("refusal changed the profile")
							}
							return
						}
						if err != nil {
							t.Fatal(err)
						}
						assertTagRow(t, dir, KeyTierWorkerModel, id)
						pin, ok := CrewPinAt(dir, crewroute.Worker)
						if !ok || pin.Model != id || resolveCrewPin(pin, providers).Send != id {
							t.Errorf("saved pin = %+v, present=%v, send=%q", pin, ok, resolveCrewPin(pin, providers).Send)
						}
					})
				})
			}
		}
	}
}

// C5 checks the route and the two writers that could save a catalog substitute.
func TestCrewSendsTheExactOllamaTagInACatalogLineage(t *testing.T) {
	dir := tagProfile(t)
	const id = "ollama/glm-5.3-flash:latest"
	options, models := tagListing(t, dir, "glm-5.3-flash:latest")
	rememberTagListing(t, options, models)
	// The stock fixture includes the z-ai row. Add an Ollama-prefixed catalog
	// row too because it has exactly the qualified tag's lineage.
	widenCrewCatalog(t, catalog.Model{ID: "ollama/glm-5.3-flash", PromptPrice: 1e-6, CompletionPrice: 2e-6, Parameters: []string{"tools"}})
	providers := CrewProvidersAt(dir)
	pin := CrewPin{Model: id, Provider: "ollama"}
	if route := resolveCrewPin(pin, providers); route.Send != id || route.Provider != "ollama" || route.Kind != crewroute.Local {
		t.Errorf("resolved local pin = %+v, want %s on Ollama", route, id)
	}
	if err := SetCrewPin(dir, crewroute.Worker, pin.String()); err != nil {
		t.Errorf("set local crew pin: %v", err)
	} else {
		assertTagRow(t, dir, KeyTierWorkerModel, id)
		saved, ok := CrewPinAt(dir, crewroute.Worker)
		if !ok || resolveCrewPin(saved, providers).Send != id {
			t.Errorf("saved pin = %+v, present=%v, send=%q", saved, ok, resolveCrewPin(saved, providers).Send)
		}
	}
	if err := ApplyTaskModels(context.Background(), dir, TaskModelsChange{
		AuxiliarySet: true, Auxiliary: &pin, RolePins: map[roles.Role]*CrewPin{roles.RoleInsight: &pin},
	}); err != nil {
		t.Errorf("save exact Auxiliary and Insight: %v", err)
	} else {
		assertTagRow(t, dir, KeyTierLowModel, id)
		assertTagRow(t, dir, KeyModelRoles, string(roles.RoleInsight)+":"+id)
	}
}

// A rename re-spells a saved tag even when the listing is cold.
func TestRenameConnectionKeepsSavedOllamaTags(t *testing.T) {
	for _, written := range []string{"ollama", "lab"} {
		t.Run(written, func(t *testing.T) {
			dir := tagProfile(t)
			tagListing(t, dir, "flint:latest")
			if err := writeProfileValue(dir, KeyTierReflexModel, "ollama/flint:latest"); err != nil {
				t.Fatal(err)
			}
			if written == "lab" {
				sources := PersistedSources(dir)
				sources[0].Written = written
				if err := writeProfileValue(dir, keyModelSources, sources); err != nil {
					t.Fatal(err)
				}
			}
			changed, err := RenameConnectionModels(dir, "ollama", "lab")
			if err != nil || !slices.Equal(changed, []string{KeyTierReflexModel}) {
				t.Fatalf("rename = %v, %v", changed, err)
			}
			assertTagRow(t, dir, KeyTierReflexModel, "lab/flint:latest")
			if written == "lab" {
				const id = "lab/flint:latest"
				applyTaskModels(t, dir, TaskModelsChange{
					One: &CrewPin{Model: "flint:latest", Provider: "lab"},
					Served: func(model, provider string) (string, bool) {
						return id, model == id && provider == "lab"
					},
				})
				assertTagRow(t, dir, KeyTaskModelsOne, id+"@lab")
			}
		})
	}
}
