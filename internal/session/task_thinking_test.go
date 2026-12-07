package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestJournalThinkingTokensSumsEndedCalls(t *testing.T) {
	path := filepath.Join(t.TempDir(), "7.jsonl")
	lines := `{"type":"flight","flight":{"model":"m","phase":"started"}}
{"type":"flight","flight":{"model":"m","phase":"ended","reasoning":1200}}
{"type":"message","text":"flight"}
{"type":"flight","flight":{"model":"m","phase":"ended","reasoning":900}}
`
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := journalThinkingTokens(path); got != 2100 {
		t.Fatalf("journalThinkingTokens = %d, want 2100", got)
	}
}
