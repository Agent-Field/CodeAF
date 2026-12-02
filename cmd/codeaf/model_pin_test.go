package main

import (
	"errors"
	"testing"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/crewroute"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestConversationDefaultPinsTaskCrewWithPoolOff(t *testing.T) {
	const savedModel = "deepseek/deepseek-v4.1-flash-1017"
	const envModel = "deepseek/deepseek-v4.1-flash"
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEAF_HOME", t.TempDir())
	t.Setenv("CODEAF_MODEL", envModel)
	t.Setenv("CODEAF_MODEL_POOL", "off")
	t.Setenv("OPENROUTER_API_KEY", "sk-or-v1-test-fixture")
	oldCatalog, oldHistory := config.CrewCatalog, config.CrewHistory
	t.Cleanup(func() { config.CrewCatalog, config.CrewHistory = oldCatalog, oldHistory })
	config.CrewHistory = func(string) config.CrewDay { return config.CrewDay{SpentUSD: 1} }
	config.CrewCatalog = func() []catalog.Model {
		return []catalog.Model{
			{ID: savedModel, PromptPrice: 1e-6, CompletionPrice: 1e-6, Parameters: []string{"tools"}},
			{ID: envModel, PromptPrice: 1e-6, CompletionPrice: 1e-6, Parameters: []string{"tools"}},
			{ID: "meta/muse-ember", PromptPrice: 1e-8, CompletionPrice: 1e-8, IntelligenceIndex: 99, CodingIndex: 99, Parameters: []string{"tools"}},
		}
	}
	for _, tc := range []struct{ name, saved, want string }{
		{"environment", "", envModel},
		{"saved default", savedModel, savedModel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.saved != "" {
				t.Setenv("CODEAF_MODEL", "")
				if err := config.WriteChatModel(dir, tc.saved); err != nil {
					t.Fatal(err)
				}
			}
			proc := &v3Process{Settings: config.Config{ProfileDir: dir, Model: envModel}}
			cfg, _, _, err := v3ConfigFor(proc, v3Options{Interactive: true}, t.TempDir(), session.Place{}, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.RouteCrew == nil {
				t.Fatal("pinned tasks must retain crew spending admission")
			}
			ask := config.CrewAsk{ChatModel: cfg.Model, Task: crewroute.Task{Text: "Fix the tests"}}
			d, err := cfg.RouteCrew(ask)
			if err != nil {
				t.Fatal(err)
			}
			for _, seat := range crewroute.Seats {
				if got := d.Seat(seat).Send; got != tc.want {
					t.Errorf("%s resolved %q, want %q", seat, got, tc.want)
				}
			}
			if !cfg.OneModel {
				t.Error("auxiliary roles can select a different model")
			}
			if err := config.SetCrewCap(dir, "0.50"); err != nil {
				t.Fatal(err)
			}
			if _, err := cfg.RouteCrew(ask); !errors.Is(err, config.ErrCrewAtCap) {
				t.Errorf("over-cap pinned task returned %v", err)
			}
		})
	}
}

func TestFactoryDefaultUsesChosenChatModel(t *testing.T) {
	const chosen = "deepseek/deepseek-v4.1-flash-1017"
	for _, saved := range []bool{false, true} {
		_, _, _ = useLocalHome(t)
		profile := config.ProfileDir()
		t.Setenv("CODEAF_MODEL", chosen)
		if saved {
			t.Setenv("CODEAF_MODEL", "vendor/env")
			if err := config.WriteChatModel(profile, chosen); err != nil {
				t.Fatal(err)
			}
		}
		host := &appFactoryHost{profile: profile, parent: func() session.Config {
			return session.Config{Model: "meta/muse-ember"}
		}}
		runner, ok := host.runnerModels()
		if !ok || !runner.OneModel || runner.Launch != chosen {
			t.Errorf("saved=%t: runner resolved %+v, want a pin to %s", saved, runner, chosen)
		}
	}
}

func TestLibraryRouteIgnoresFactoryLaunchPin(t *testing.T) {
	_, _, _ = useLocalHome(t)
	previous := factoryWorkerParent()
	t.Cleanup(func() { setFactoryProcess(func() { factoryProcess.parent = previous }) })
	setFactoryModelPin("meta/muse-ember", true)
	const chosen = "deepseek/deepseek-v4.1-flash-1017"
	model, err := roleBuildRoute(config.Config{ProfileDir: config.ProfileDir(), Model: chosen}, chosen)
	if err != nil || model != chosen {
		t.Fatalf("Library estimate model = %q, %v; want %s", model, err, chosen)
	}
}
