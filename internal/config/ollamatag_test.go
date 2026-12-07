package config

import (
	"strings"
	"testing"
)

// AN OLLAMA TAG IS NOT A THINKING LEVEL: `ollama/flint:latest` is the model's
// own name, and only a colon after the tag can carry a level.
func TestTierValueAcceptsOllamaModelTags(t *testing.T) {
	for _, value := range []string{
		"ollama/flint:latest",
		"Ollama/qwen3:0.6b",
		"ollama/qwen3:0.6b:high",
		"ollama/hf.co/owner/model-GGUF:Q4_K_M",
	} {
		if err := ValidateTierValue(value); err != nil {
			t.Errorf("ValidateTierValue(%q) = %v, want nil", value, err)
		}
		if _, _, err := ParseCrewPin(value); err != nil {
			t.Errorf("ParseCrewPin(%q) = %v, want nil", value, err)
		}
	}
	for _, value := range []string{"ollama/qwen3:0.6b:hgih", "vendor/model:latest", "vendor/ollama/model:hgih"} {
		if err := ValidateTierValue(value); err == nil {
			t.Errorf("ValidateTierValue(%q) = nil, want a refusal", value)
		}
	}
	dir := t.TempDir()
	if err := writeTierModel(dir, ModelTierReflex, "ollama/flint:latest"); err != nil {
		t.Fatalf("writing the reflex row: %v", err)
	}
	if got := TierModelAt(dir, ModelTierReflex); got != "ollama/flint:latest" {
		t.Fatalf("reflex row = %q, want ollama/flint:latest", got)
	}
}

// A NEAR-MISS LEVEL IS STILL REFUSED ON AN OLLAMA MODEL. `:off`, `:none`, `:max`,
// `:xhigh` and `:minimal` are words somebody types meaning a thinking level
// that does not exist here, and the manual promises they are refused with the
// same sentence on every pin. No Ollama tag is spelled that way, so reading
// them as tags would only move the failure to the first provider call.
func TestTierValueStillRefusesNearMissLevelsOnOllamaModels(t *testing.T) {
	for _, value := range []string{
		"ollama/qwen3:off",
		"ollama/qwen3:none",
		"ollama/qwen3:max",
		"ollama/qwen3:xhigh",
		"ollama/qwen3:minimal",
		"Ollama/qwen3:OFF",
		"ollama/hf.co/owner/model-GGUF:max",
		"ollama/qwen3:0.6b:off",
	} {
		err := ValidateTierValue(value)
		if err == nil || !strings.Contains(err.Error(), "is not a thinking level") {
			t.Errorf("ValidateTierValue(%q) = %v, want the thinking-level refusal", value, err)
		}
		if _, _, err := ParseCrewPin(value); err == nil {
			t.Errorf("ParseCrewPin(%q) = nil, want a refusal", value)
		}
	}
	// And the tags that look nothing like a level stay accepted.
	for _, value := range []string{"ollama/qwen3:latest", "ollama/qwen3:8b", "ollama/qwen3:thinking", "ollama/qwen3:q4_K_M"} {
		if err := ValidateTierValue(value); err != nil {
			t.Errorf("ValidateTierValue(%q) = %v, want nil", value, err)
		}
	}
}
