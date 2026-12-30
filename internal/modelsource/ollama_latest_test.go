package modelsource

import "testing"

func TestContract4And8ListedID(t *testing.T) {
	for _, tt := range []struct{ source, id, want string }{
		{"ollama", "flint:latest", "flint"},
		{"ollama", "flint:latest:latest", "flint"},
		{"OLLAMA", "Flint:latest", "Flint"},
		{"ollama", ":latest", ":latest"},
		{"ollama", "", ""},
		{"ollama", "Flint:Latest", "Flint:Latest"},
		{"ollama", "hf.co/user/repo:latest", "hf.co/user/repo"},
		{"ollama", "qwen3:8b", "qwen3:8b"},
		{"custom", "flint:latest", "flint:latest"},
		{"openrouter", "ollama/flint:latest", "ollama/flint:latest"},
	} {
		if got := ListedID(tt.source, tt.id); got != tt.want {
			t.Errorf("ListedID(%q, %q) = %q, want %q", tt.source, tt.id, got, tt.want)
		}
	}
}
