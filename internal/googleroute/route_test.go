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

// C1, C5, C6: OpenRouter routes at openrouter.ai and local routes accept any
// model for Google data (ZDR is enforced at send time); direct providers,
// ollama.com, public custom endpoints, and non-openrouter.ai OpenRouter hosts
// stay refused.
func TestSafeModel(t *testing.T) {
	openRouter := modelsource.Connected{Source: modelsource.Source{ID: "openrouter"}, Address: "https://openrouter.ai/api/v1"}
	openRouterEdge := modelsource.Connected{Source: modelsource.Source{ID: "openrouter"}, Address: "https://edge.openrouter.ai/v1"}
	openRouterOtherHost := modelsource.Connected{Source: modelsource.Source{ID: "openrouter"}, Address: "https://openrouter.ai.example.com/v1"}
	openRouterTrailingDot := modelsource.Connected{Source: modelsource.Source{ID: "openrouter"}, Address: "https://openrouter.ai./v1"}
	openRouterLocal := modelsource.Connected{Source: modelsource.Source{ID: "openrouter"}, Address: "http://127.0.0.1:9000/v1"}
	ollamaLocal := modelsource.Connected{Source: modelsource.Source{ID: "ollama"}, Address: "http://localhost:11434/v1"}
	customPrivate := modelsource.Connected{Source: modelsource.Source{ID: "custom-local"}, Address: "http://10.9.2.3/v1"}
	customPublic := modelsource.Connected{Source: modelsource.Source{ID: "custom-public"}, Address: "https://api.example.com/v1"}
	directDeepSeek := modelsource.Connected{Source: modelsource.Source{ID: "deepseek"}, Address: "https://api.deepseek.com/v1"}
	directQwen := modelsource.Connected{Source: modelsource.Source{ID: "qwen"}, Address: "https://dashscope.aliyuncs.com/compatible-mode/v1"}
	directZAI := modelsource.Connected{Source: modelsource.Source{ID: "z-ai"}, Address: "https://api.z.ai/api/paas/v4"}
	ollamaCloud := modelsource.Connected{Source: modelsource.Source{ID: "ollama"}, Address: "https://ollama.com/v1"}

	for _, tt := range []struct {
		name  string
		route modelsource.Connected
		model string
		want  bool
	}{
		{"claude on openrouter", openRouter, "anthropic/claude-sonnet-5.5", true},
		{"gpt on openrouter", openRouter, "openai/gpt-5.2", true},
		{"gemini on openrouter", openRouter, "google/gemini-3.5-flash", true},
		{"deepseek on openrouter", openRouter, "deepseek/deepseek-v4.1-flash", true},
		{"qwen on openrouter", openRouter, "qwen/qwen3-coder", true},
		{"openrouter auto", openRouter, "openrouter/auto", true},
		{"openrouter free", openRouter, "openrouter/free", true},
		{"edge subdomain deepseek", openRouterEdge, "deepseek/deepseek-v4.1-flash", true},
		{"leading tilde alias", openRouter, "~deepseek/deepseek-v4.1-flash", true},
		{"effort suffix", openRouter, "deepseek/deepseek-v4.1-flash:high", true},
		{"free suffix with tilde", openRouter, "~qwen/qwen3-coder:free", true},
		{"gpt-oss on openrouter", openRouter, "openai/gpt-oss-120b", true},
		{"gemma on openrouter", openRouter, "google/gemma-3-27b-it", true},
		{"flux media on openrouter", openRouter, "black-forest-labs/flux.2-pro", true},
		{"openrouter local allows any", openRouterLocal, "deepseek/deepseek-v4.1-flash", true},
		{"ollama local allows any", ollamaLocal, "openai/gpt-oss-120b", true},
		{"custom private allows any", customPrivate, "qwen/qwen3-coder", true},
		{"openrouter other host refused", openRouterOtherHost, "anthropic/claude-sonnet-5.5", false},
		{"openrouter trailing dot refused", openRouterTrailingDot, "anthropic/claude-sonnet-5.5", false},
		{"custom public refused", customPublic, "anthropic/claude-sonnet-5.5", false},
		{"direct deepseek refused", directDeepSeek, "deepseek/deepseek-v4.1-flash", false},
		{"direct qwen refused", directQwen, "qwen/qwen3-coder", false},
		{"direct z-ai refused", directZAI, "glm-5", false},
		{"ollama cloud refused", ollamaCloud, "google/gemini-3.5-flash", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := SafeModel(tt.route, tt.model); got != tt.want {
				t.Errorf("SafeModel(%q, %q, %q) = %v, want %v", tt.route.Source.ID, tt.route.Address, tt.model, got, tt.want)
			}
		})
	}
}

// C9: Refusal strings explain OpenRouter zero-retention or local routing without naming model families.
func TestRefusalStrings(t *testing.T) {
	if want := "Gmail and Calendar only work through OpenRouter with zero data retention, or with a model on your own computer. Switch models to use them."; ToolRefusal != want {
		t.Errorf("ToolRefusal = %q, want %q", ToolRefusal, want)
	}
	if want := "This chat contains Gmail or Calendar content, so it can only continue through OpenRouter with zero data retention, or with a model on your own computer."; ChatRefusal != want {
		t.Errorf("ChatRefusal = %q, want %q", ChatRefusal, want)
	}
	if want := "Afi is paused: its model is not on OpenRouter or on your own computer, so your Gmail and Calendar never leave for a provider that may keep or train on them."; AfiIdle != want {
		t.Errorf("AfiIdle = %q, want %q", AfiIdle, want)
	}
}
