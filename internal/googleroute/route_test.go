package googleroute

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/modelsource"
)

// C1: Google data can go only to the router with the data policy or an allowed local route.
func TestSafe(t *testing.T) {
	for _, tt := range []struct {
		id, address string
		want        bool
	}{
		{"openrouter", "https://openrouter.ai/api/v1", true},
		{"openrouter", "https://edge.openrouter.ai/v1", true},
		{"openrouter", "https://openrouter.ai./v1", false},
		{"openrouter", "https://openrouter.ai.example.com", false},
		{"openrouter", "http://127.8.0.1:9000/v1", true},
		{"openrouter", "http://192.168.2.1/v1", true},
		{"deepseek", "http://localhost/v1", false},
		{"z-ai", "http://localhost/v1", false},
		{"moonshot", "http://localhost/v1", false},
		{"minimax", "http://localhost/v1", false},
		{"qwen", "http://localhost/v1", false},
		{"aiand", "http://localhost/v1", false},
		{"opencode-go", "http://localhost/v1", false},
		{"codex", "http://localhost/v1", false},
		{"claude-code", "http://localhost/v1", false},
		{"ollama", "http://localhost:11434/v1", true},
		{"ollama", "https://mybox.local/v1", true},
		{"ollama", "https://ollama.com/v1", false},
		{"ollama", "https://api.ollama.com/v1", false},
		{"ollama", "https://api.ollama.com./v1", false},
		{"custom", "http://localhost./v1", true},
		{"custom-local", "http://localhost/v1", true},
		{"custom", "http://127.9.2.3/v1", true},
		{"custom", "http://10.9.2.3/v1", true},
		{"custom", "http://172.31.2.3/v1", true},
		{"custom", "http://192.168.2.3/v1", true},
		{"custom", "http://[::1]:8080/v1", true},
		{"custom", "http://[::1%25lo]:8080/v1", true},
		{"custom", "http://[fd12::1%25eth0]:8080/v1", true},
		{"custom", "http://[fc00::1]/v1", true},
		{"custom", "http://[::ffff:127.0.0.1]/v1", true},
		{"custom", "http://[::ffff:8.8.8.8]/v1", false},
		{"custom", "http://[fe80::1%25eth0]/v1", false},
		{"custom", "http://8.8.8.8/v1", false},
		{"custom", "http://172.32.0.1/v1", false},
		{"custom", "https://mybox.local", false},
		{"custom", "https://api.example.com", false},
		{"custom", "http://host.docker.internal", false},
		{"custom", "http://127.0.0.1.evil.com", false},
		{"custom", "http://127.0.0.1@evil.com/", false},
		{"custom", "http://[::1", false},
		{"custom", "", false},
		{"", "", false},
		{"unknown", "http://localhost", false},
	} {
		t.Run(tt.id+"/"+tt.address, func(t *testing.T) {
			route := modelsource.Connected{Source: modelsource.Source{ID: tt.id}, Address: tt.address}
			if got := Safe(route); got != tt.want {
				t.Errorf("Safe(%q, %q) = %v, want %v", tt.id, tt.address, got, tt.want)
			}
		})
	}
}

// C11: OpenRouter routes allow only first-party ZDR families after normalising
// case, one leading ~, and any :suffix, excluding openai/gpt-oss. Local routes
// keep accepting any model.
func TestSafeModel(t *testing.T) {
	openRouter := modelsource.Connected{Source: modelsource.Source{ID: "openrouter"}, Address: "https://openrouter.ai/api/v1"}
	openRouterEdge := modelsource.Connected{Source: modelsource.Source{ID: "openrouter"}, Address: "https://edge.openrouter.ai/v1"}
	openRouterLocal := modelsource.Connected{Source: modelsource.Source{ID: "openrouter"}, Address: "http://127.0.0.1:9000/v1"}
	ollamaLocal := modelsource.Connected{Source: modelsource.Source{ID: "ollama"}, Address: "http://localhost:11434/v1"}
	customPrivate := modelsource.Connected{Source: modelsource.Source{ID: "custom-local"}, Address: "http://10.9.2.3/v1"}
	directDeepSeek := modelsource.Connected{Source: modelsource.Source{ID: "deepseek"}, Address: "https://api.deepseek.com/v1"}
	ollamaCloud := modelsource.Connected{Source: modelsource.Source{ID: "ollama"}, Address: "https://ollama.com/v1"}

	for _, tt := range []struct {
		name  string
		route modelsource.Connected
		model string
		want  bool
	}{
		{"claude", openRouter, "anthropic/claude-sonnet-5.5", true},
		{"gpt", openRouter, "openai/gpt-5.2", true},
		{"gemini", openRouter, "google/gemini-3.5-flash", true},
		{"edge subdomain", openRouterEdge, "anthropic/claude-opus-4", true},
		{"uppercase and whitespace", openRouter, "  ANTHROPIC/CLAUDE-SONNET-5.5  ", true},
		{"leading tilde", openRouter, "~openai/gpt-5.2", true},
		{"effort suffix", openRouter, "openai/gpt-5.2:high", true},
		{"free suffix", openRouter, "~GOOGLE/GEMINI-3.5-FLASH:free", true},
		{"media gemini", openRouter, "google/gemini-3-pro-image-preview", true},
		{"media gpt", openRouter, "openai/gpt-image-1", true},
		{"double tilde refused", openRouter, "~~anthropic/claude-sonnet-5.5", false},
		{"deepseek refused", openRouter, "deepseek/deepseek-v4.1-flash", false},
		{"qwen refused", openRouter, "qwen/qwen3-coder", false},
		{"openrouter auto refused", openRouter, "openrouter/auto", false},
		{"openrouter stealth refused", openRouter, "openrouter/free", false},
		{"gpt-oss refused", openRouter, "openai/gpt-oss-120b", false},
		{"gpt-oss exact refused", openRouter, "openai/gpt-oss", false},
		{"gpt-oss normalised refused", openRouter, " ~OPENAI/GPT-OSS-20B:free ", false},
		{"gemma refused", openRouter, "google/gemma-3-27b-it", false},
		{"flux media refused", openRouter, "black-forest-labs/flux.2-pro", false},
		{"empty model refused", openRouter, "", false},
		{"bare prefix refused", openRouter, "anthropic/claude-", false},
		{"bare prefix with suffix refused", openRouter, "openai/gpt-:high", false},
		{"openrouter local allows any", openRouterLocal, "deepseek/deepseek-v4.1-flash", true},
		{"ollama local allows any", ollamaLocal, "openai/gpt-oss-120b", true},
		{"custom private allows any", customPrivate, "qwen/qwen3-coder", true},
		{"direct deepseek refuses claude", directDeepSeek, "anthropic/claude-sonnet-5.5", false},
		{"ollama cloud refuses gemini", ollamaCloud, "google/gemini-3.5-flash", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := SafeModel(tt.route, tt.model); got != tt.want {
				t.Errorf("SafeModel(%q, %q, %q) = %v, want %v", tt.route.Source.ID, tt.route.Address, tt.model, got, tt.want)
			}
		})
	}
}

func TestRefusalStrings(t *testing.T) {
	if want := "Gmail and Calendar only work with Claude, GPT or Gemini models through OpenRouter, or a model on your own computer, so your Google data never reaches a provider that may train on it. Switch models to use them."; ToolRefusal != want {
		t.Errorf("ToolRefusal = %q, want %q", ToolRefusal, want)
	}
	if want := "This chat contains Gmail or Calendar content, so it can only continue with a Claude, GPT or Gemini model through OpenRouter, or a model on your own computer."; ChatRefusal != want {
		t.Errorf("ChatRefusal = %q, want %q", ChatRefusal, want)
	}
	if want := "Afi is paused: its model is not a Claude, GPT or Gemini model through OpenRouter, or a model on your own computer, so your Gmail and Calendar never leave for a provider that may train on them."; AfiIdle != want {
		t.Errorf("AfiIdle = %q, want %q", AfiIdle, want)
	}
}
