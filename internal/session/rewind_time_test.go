package session

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

// A TURN THE PERSON MADE NOW SHOWS ITS REAL TIME IN THE REWIND CHOOSER, whatever
// the session wrote beside their words. The chooser reads each turn point's time
// off the transcript row the point names, so every turn point must name a user
// row that carries the instant its line was written — never the zero time.
//
// Three turns, three doors: plain words; words with a skills block beside them
// (the journal keeps what the person typed, the model reads more); and a
// correction spliced into running work.
func TestEveryTurnPointNamesARowWithItsInstant(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) { c.SessionFile = path })
	const block = "\n\n<skills>use them</skills>"
	skilled := userText("check a.go" + block)
	skilled.said = "check a.go"
	steer := userText("also b.go")
	steer.crossed = &SteerMark{Consumed: true, Landing: "read at the next step"}
	agent.presentation.remember(skilled.message, &messagePresentation{SkillsBlock: block})

	started := time.Now()
	agent.mu.Lock()
	agent.recordUserLocked(userText("plain words"))
	agent.recordUserLocked(skilled)
	agent.recordUserLocked(steer)
	agent.mu.Unlock()
	finished := time.Now()

	entries := agent.Transcript()
	turns := 0
	for _, point := range agent.RewindPoints() {
		if !point.Turn {
			continue
		}
		turns++
		if point.Entry < 0 || point.Entry >= len(entries) {
			t.Fatalf("point %d names row %d of a %d-row transcript", point.Index, point.Entry, len(entries))
		}
		row := entries[point.Entry]
		if row.Role != "user" {
			t.Fatalf("point %d names %+v, want the person's own row", point.Index, row)
		}
		if row.At.IsZero() || row.At.Before(started) || row.At.After(finished) {
			t.Fatalf("the turn %q reads back at %v, want its own instant within [%v, %v]", row.Text, row.At, started, finished)
		}
	}
	if turns != 3 {
		t.Fatalf("%d turn points, want 3", turns)
	}
}

// A POINT'S TIME IS READ OFF THE ROW IT NAMES, so the row has to be the person's
// own after a script has run. The calls a script made are rows of their own in
// the transcript, drawn from the journal; a point counted without them names a
// row that many places early, and the chooser would show another row's time.
func TestRewindPointNamesItsOwnRowAfterAScriptCall(t *testing.T) {
	const first, second = "2026-10-15T14:00:00Z", "2026-10-15T15:30:00Z"
	path := filepath.Join(t.TempDir(), "session.jsonl")
	file, _, err := openSessionFile(path, t.TempDir(), "test/model", "")
	if err != nil {
		t.Fatal(err)
	}
	call := ai.ToolCall{ID: "c1", Type: "function", Function: ai.ToolCallFunction{Name: "script", Arguments: "{}"}}
	for _, line := range []sessionEntry{
		{Type: "message", Role: "user", Content: "first", Timestamp: first},
		{Type: "message", Role: "assistant", Content: "running it", ToolCalls: []ai.ToolCall{call}, Timestamp: first},
		{Type: "message", Role: "tool", ToolCallID: "c1", Content: "result", Timestamp: first},
		{Type: "nested", Nested: &journalNested{Parent: "c1", CallID: "n1", Tool: "read", Args: "{}", Output: "one"}},
		{Type: "nested", Nested: &journalNested{Parent: "c1", CallID: "n2", Tool: "read", Args: "{}", Output: "two"}},
		{Type: "message", Role: "assistant", Content: "done", Timestamp: first},
		{Type: "message", Role: "user", Content: "second", Timestamp: second},
		{Type: "message", Role: "assistant", Content: "ok", Timestamp: second},
	} {
		file.writeLine(line)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	a, _ := newTestAgent(t, &refusingCompleter{t}, func(c *Config) { c.SessionFile = path })
	entries := a.Transcript()
	want := map[string]time.Time{"first": lineInstant(first), "second": lineInstant(second)}
	turns := 0
	for _, point := range a.RewindPoints() {
		if !point.Turn {
			continue
		}
		turns++
		if point.Entry < 0 || point.Entry >= len(entries) {
			t.Fatalf("point %d names row %d of a %d-row transcript", point.Index, point.Entry, len(entries))
		}
		row := entries[point.Entry]
		if row.Role != "user" || row.Text != point.Said {
			t.Fatalf("point %d (%q) names %+v, want the person's own row", point.Index, point.Said, row)
		}
		if !row.At.Equal(want[point.Said]) {
			t.Fatalf("point %d (%q) reads %v, want %v", point.Index, point.Said, row.At, want[point.Said])
		}
	}
	if turns != 2 {
		t.Fatalf("%d turn points, want 2", turns)
	}
}
