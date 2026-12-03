package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// An answer read back from the record carries how long the agent thought
// before it ("Thinking · 14s"); a message the record never timed carries none.
func TestAppEntriesCarryAnAnswersThinkingTime(t *testing.T) {
	items := []session.DisplayEntry{
		{Role: "user", Text: "run the suite"},
		{Role: "assistant", Text: "the suite is green", Answer: true, DisplayExtras: &session.DisplayExtras{ThinkingMS: 14000}},
		{Role: "user", Text: "and again"},
		{Role: "assistant", Text: "still green", Answer: true},
	}
	entries := appEntriesOf("a1", items, time.Now(), nil)
	thought := map[string]int64{}
	for _, e := range entries {
		if e.Kind == appwire.EntryAnswer {
			thought[e.Text] = e.ThinkingMS
		}
	}
	if thought["the suite is green"] != 14000 {
		t.Fatalf("thinking = %v, want 14000 on the first answer", thought)
	}
	if thought["still green"] != 0 {
		t.Fatalf("an untimed answer carries %dms", thought["still green"])
	}
	if !(&appBackend{}).TimesEntryThinking() {
		t.Fatal("the engine does not say it times thinking")
	}
}
