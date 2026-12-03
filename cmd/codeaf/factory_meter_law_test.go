package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// ── LAW: NO FACTORY SERVICE HOLDS A PROVIDER KEY IN AN ORGANIZATION ───────
//
// In an organization the Factory's services (the runner, SWE-AF and PR-AF)
// reach their model through the organization server's Factory model door, so
// every call is metered into the Factory ledger and held to the job's budget
// and the organization's caps. A service that held the provider key could
// spend around the door; one did, and a job its own view priced at $0.00027
// cost $0.56 (docs/organizations.md). So, in every way the organization is
// deployed:
//
//   - a Factory service's provider-key variable is its door access, never the key;
//   - its model address is the door;
//   - no Factory service is handed any provider-key setting at all;
//   - the runner's own code reads only its access, never a key.
//
// The organization server is the one service that holds the key. A solo
// factory, with no organization server, keeps its own key: it is not here.

var factoryServices = []string{"runner", "swe-af", "pr-af"}

// providerKeyName matches a setting that carries a provider's key.
var providerKeyName = regexp.MustCompile(`(?i)(OPENROUTER_API_KEY|OPENAI_API_KEY|ANTHROPIC_API_KEY|GEMINI_API_KEY|GOOGLE_API_KEY|` +
	`DEEPSEEK_API_KEY|CODEAF_HOSTED_MODEL_KEY|CODEAF_FACTORY_MODEL_KEY)`)

const factoryDoorAddress = "http://codeaf:8787/v1/factory/model"

func TestLawNoFactoryServiceHoldsAProviderKeyInCompose(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "org", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Services map[string]struct {
			Environment map[string]string `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, name := range factoryServices {
		env, ok := doc.Services[name]
		if !ok {
			t.Fatalf("compose.yaml has no %s service", name)
		}
		for key, value := range env.Environment {
			if key == "OPENROUTER_API_KEY" {
				if !regexp.MustCompile(`^\$\{CODEAF_FACTORY_[A-Z]+_MODEL_TOKEN:\?`).MatchString(value) {
					t.Errorf("%s: OPENROUTER_API_KEY is %q, want the service's Factory model access", name, value)
				}
				continue
			}
			if providerKeyName.MatchString(key) {
				t.Errorf("%s is handed the provider-key setting %s", name, key)
			}
			if providerKeyName.MatchString(value) {
				t.Errorf("%s: %s reads a provider key (%s)", name, key, value)
			}
		}
		if got := env.Environment["CODEAF_BASE_URL"]; got != factoryDoorAddress {
			t.Errorf("%s: CODEAF_BASE_URL is %q, want the Factory model door %s", name, got, factoryDoorAddress)
		}
	}
	if doc.Services["codeaf"].Environment["CODEAF_FACTORY_RUNNER_MODEL_TOKEN"] == "" {
		t.Error("the organization server is not given the Factory services' accesses")
	}
}

func TestLawNoFactoryServiceHoldsAProviderKeyOnRailway(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "org", "railway", "make-template.sh"))
	if err != nil {
		t.Fatal(err)
	}
	// Each service's variables run from its `service NAME IMAGE \` line to the
	// first line that does not continue it.
	lines := strings.Split(string(raw), "\n")
	for _, name := range factoryServices {
		var vars []string
		for i, line := range lines {
			if !strings.HasPrefix(line, "service "+name+" ") {
				continue
			}
			for j := i + 1; j < len(lines); j++ {
				vars = append(vars, strings.Trim(strings.TrimSpace(strings.TrimSuffix(lines[j], "\\")), `'"`))
				if !strings.HasSuffix(lines[j], "\\") {
					break
				}
			}
		}
		if len(vars) == 0 {
			t.Fatalf("make-template.sh makes no %s service", name)
		}
		door := false
		for _, v := range vars {
			key, value, _ := strings.Cut(v, "=")
			switch {
			case key == "OPENROUTER_API_KEY":
				if !regexp.MustCompile(`^\$\{\{codeaf\.CODEAF_FACTORY_[A-Z]+_MODEL_TOKEN\}\}$`).MatchString(value) {
					t.Errorf("railway %s: OPENROUTER_API_KEY is %q, want the service's Factory model access", name, value)
				}
			case providerKeyName.MatchString(key) || providerKeyName.MatchString(value):
				t.Errorf("railway %s is handed a provider key: %s", name, v)
			case key == "CODEAF_BASE_URL":
				door = value == "$FACTORY_DOOR"
			}
		}
		if !door {
			t.Errorf("railway %s does not reach its model through the Factory model door", name)
		}
	}
}

// The runner's own code that talks to the door reads only the runner's access.
func TestLawTheRunnersDoorCodeReadsNoProviderKey(t *testing.T) {
	for _, file := range []string{"factory_meter_client.go", "factory_agentfield_run.go"} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "//") {
				continue
			}
			if providerKeyName.MatchString(line) {
				t.Errorf("%s reads a provider key: %s", file, strings.TrimSpace(line))
			}
		}
	}
	for _, script := range []string{"runner.py", "node-entrypoint.sh"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "org", "scripts", script))
		if err != nil {
			t.Fatal(err)
		}
		if m := regexp.MustCompile(`CODEAF_HOSTED_MODEL_KEY|CODEAF_FACTORY_MODEL_KEY`).Find(raw); m != nil {
			t.Errorf("%s reads the organization server's provider key %s", script, m)
		}
	}
}
