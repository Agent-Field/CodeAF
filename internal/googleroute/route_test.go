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
