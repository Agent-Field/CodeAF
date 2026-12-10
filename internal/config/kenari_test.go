package config

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/catalog"
)

// TestAKenariEndpointReadsItsOwnKeyFirst pins the boundary the Kenari rung
// draws: on a kenari.id endpoint, KENARI_API_KEY outranks the OpenRouter and
// OpenAI compatibility variables — whose keys belong to other services —
// and on every other endpoint the variable is ignored entirely, so a Kenari
// key in a shared shell cannot leak onto OpenRouter.
func TestAKenariEndpointReadsItsOwnKeyFirst(t *testing.T) {
	profile := map[string]json.RawMessage{
		KeyAPIKey: json.RawMessage(`"profile-key"`),
	}
	t.Setenv("KENARI_API_KEY", "kenari-key")
	t.Setenv("OPENROUTER_API_KEY", "openrouter-key")
	t.Setenv("OPENAI_API_KEY", "openai-key")
	t.Setenv("CODEAF_BASE_URL", "https://kenari.id/v1")
	key, source := apiKeyResolution(profile)
	if key != "kenari-key" {
		t.Errorf("key = %q, want the Kenari rung first on a Kenari endpoint", key)
	}
	if source != APIKeySourceKenari {
		t.Errorf("source = %q, want %q", source, APIKeySourceKenari)
	}

	// Without the Kenari variable the shipped custom order still answers:
	// OPENROUTER_API_KEY first, then OPENAI_API_KEY (any shape), then the
	// profile — the Kenari rung only ever PREPENDS its own variable.
	t.Setenv("KENARI_API_KEY", "")
	key, source = apiKeyResolution(profile)
	if key != "openrouter-key" {
		t.Errorf("key = %q, want the shipped custom order preserved below the Kenari rung", key)
	}
	_ = source

	// On the default OpenRouter endpoint the Kenari variable is invisible:
	// the OpenRouter variable wins exactly as before.
	t.Setenv("KENARI_API_KEY", "kenari-key")
	t.Setenv("CODEAF_BASE_URL", "")
	key, source = apiKeyResolution(profile)
	if key != "openrouter-key" {
		t.Errorf("key = %q, want OPENROUTER_API_KEY on the default endpoint", key)
	}
	if source != APIKeySourceOpenRouter {
		t.Errorf("source = %q, want %q", source, APIKeySourceOpenRouter)
	}
}

// TestKenariRowsAreCandidatesOnlyByAPin pins the crew boundary the incident
// needs: a Kenari-shaped row arrives with truthful capabilities and no USD
// price, so a pin may name it while the router never weighs it at an
// invented zero. crewCatalogModel accepts the row; crewUnpriced refuses it.
func TestKenariRowsAreCandidatesOnlyByAPin(t *testing.T) {
	chat := catalog.Model{
		ID: "qwen3-7-plus", PriceUnknown: true,
		Endpoints: []string{"chat"}, OutputModalities: []string{"text"},
		InputModalities: []string{"text"},
	}
	yes := true
	chat.ToolCall = &yes
	if !crewTakesTools(chat) {
		t.Error("crewTakesTools refused a published tool_call yes")
	}
	if !crewSpeaksText(chat) {
		t.Error("crewSpeaksText refused a published chat endpoint")
	}
	if !crewUnpriced(chat) {
		t.Error("crewUnpriced priced a foreign-currency row: the router would weigh it at $0")
	}
	image := catalog.Model{
		ID: "some-image", PriceUnknown: true,
		Endpoints: []string{"images"}, OutputModalities: []string{"image"},
		InputModalities: []string{"text"},
	}
	if crewSpeaksText(image) {
		t.Error("crewSpeaksText accepted a published images endpoint as a seat")
	}
	silent := catalog.Model{ID: "no-meta-chat", PriceUnknown: true,
		OutputModalities: []string{"text"}, InputModalities: []string{"text"}}
	if crewTakesTools(silent) {
		t.Error("crewTakesTools accepted silence: capability must not be fabricated")
	}
}
