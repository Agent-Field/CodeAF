package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// A page says how many of the conversation's entries sit before it.
func TestAnEntriesPageCountsTheEntriesBeforeIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(path, remoteJournal(6), 0o600); err != nil {
		t.Fatal(err)
	}
	none := func(session.DisplayEntry) appwire.ToolFacts { return appwire.ToolFacts{} }
	all, _, older, err := appEntryPageCounted("chat", session.ReadTranscript(path), time.Time{}, map[int]appTurnMark{}, nil, "", 1000, none, nil)
	if err != nil || older != 0 || len(all) < 4 {
		t.Fatalf("whole page: %d entries, older %d, %v", len(all), older, err)
	}
	tail, more, older, err := appEntryPageCounted("chat", session.ReadTranscript(path), time.Time{}, map[int]appTurnMark{}, nil, "", 3, none, nil)
	if err != nil || !more || len(tail) != 3 || older != len(all)-3 {
		t.Fatalf("last 3 of %d: %d entries, more %v, older %d, %v", len(all), len(tail), more, older, err)
	}
}
