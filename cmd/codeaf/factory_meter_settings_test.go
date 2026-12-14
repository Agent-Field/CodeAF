package main

import (
	"os"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/config"
	codeafenv "github.com/Agent-Field/codeaf/internal/env"
)

// The Factory's model door is on when the operator gave the Factory services
// their accesses; the key it calls with is the server's own, never one of the
// services', and an access that is not one is refused without repeating it.
func TestFactoryMeterSettings(t *testing.T) {
	env := func(pairs map[string]string) func(string) string { return func(k string) string { return pairs[k] } }
	if cfg, err := factoryMeterSettings(env(map[string]string{}), "sk-or-real", ""); cfg != nil || err != nil {
		t.Fatalf("no accesses = %+v, %v; want the door off", cfg, err)
	}
	set := map[string]string{
		"CODEAF_FACTORY_RUNNER_MODEL_TOKEN": "cfs_" + strings.Repeat("r", 40),
		"CODEAF_FACTORY_SWEAF_MODEL_TOKEN":  "cfs_" + strings.Repeat("s", 40),
		"CODEAF_FACTORY_PRAF_MODEL_TOKEN":   "cfs_" + strings.Repeat("p", 40),
		"OPENROUTER_API_KEY":                "sk-or-real",
		"CODEAF_FACTORY_MODEL_UPSTREAM":     "http://modelstub:8890/api/v1",
	}
	cfg, err := factoryMeterSettings(env(set), set["OPENROUTER_API_KEY"], "")
	if err != nil || cfg == nil {
		t.Fatalf("settings = %+v, %v", cfg, err)
	}
	if cfg.UpstreamKey != "sk-or-real" || cfg.Upstream != "http://modelstub:8890/api/v1" || len(cfg.Services) != 3 ||
		cfg.Services["runner"] == "" || cfg.Services["swe-af"] == "" || cfg.Services["pr-af"] == "" {
		t.Fatalf("settings = %+v", cfg)
	}
	set["CODEAF_FACTORY_MODEL_KEY"] = "sk-or-factory"
	if cfg, _ := factoryMeterSettings(env(set), set["OPENROUTER_API_KEY"], ""); cfg.UpstreamKey != "sk-or-factory" {
		t.Fatalf("the Factory's own key = %q", cfg.UpstreamKey)
	}
	set["CODEAF_FACTORY_SWEAF_MODEL_TOKEN"] = "sk-or-leaked-provider-key"
	_, err = factoryMeterSettings(env(set), set["OPENROUTER_API_KEY"], "")
	if err == nil || !strings.Contains(err.Error(), "CODEAF_FACTORY_SWEAF_MODEL_TOKEN") || strings.Contains(err.Error(), "leaked") {
		t.Fatalf("a provider key given as an access = %v", err)
	}
}

// The server reads its settings through the real environment door, which
// panics on a name that is not codeaf's own: the provider key is read apart.
func TestFactoryMeterSettingsFromTheRealEnvironment(t *testing.T) {
	t.Setenv("CODEAF_FACTORY_RUNNER_MODEL_TOKEN", "cfs_"+strings.Repeat("r", 40))
	t.Setenv(config.APIKeyEnv, "sk-or-real")
	cfg, err := factoryMeterSettings(codeafenv.Get, os.Getenv(config.APIKeyEnv), "")
	if err != nil || cfg == nil || cfg.UpstreamKey != "sk-or-real" || cfg.Services["runner"] == "" {
		t.Fatalf("settings = %+v, %v", cfg, err)
	}
}

func TestFactoryMeterUsesCompletionBaseForQuoteRates(t *testing.T) {
	t.Setenv("CODEAF_BASE_URL", "")
	get := func(name string) string {
		if name == "CODEAF_FACTORY_RUNNER_MODEL_TOKEN" {
			return "cfs_" + strings.Repeat("r", 40)
		}
		return ""
	}
	cfg, err := factoryMeterSettings(get, "fixture", "")
	if err != nil || cfg == nil || cfg.Upstream != config.DefaultBaseURL {
		t.Fatalf("default model listing upstream = %+v, %v", cfg, err)
	}
}
