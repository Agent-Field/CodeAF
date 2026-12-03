package session

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/provider"
)

// A step's thinking is timed from its first streamed reasoning to its last,
// and a new attempt starts the clock over.
func TestReasoningBufferTimesTheThinking(t *testing.T) {
	var b reasoningBuffer
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	b.begin("test/model")
	b.writeAt(provider.StreamEvent{Kind: provider.StreamReasoning, Delta: "first", ReasoningField: "reasoning"}, start)
	b.writeAt(provider.StreamEvent{Kind: provider.StreamReasoning, Delta: "then"}, start.Add(9*time.Second))
	b.writeAt(provider.StreamEvent{Kind: provider.StreamReasoning, Delta: "last"}, start.Add(14*time.Second))
	if got := b.snapshot().ThinkingMS; got != 14000 {
		t.Fatalf("thinking = %dms, want 14000", got)
	}
	b.begin("test/model")
	if got := b.snapshot().ThinkingMS; got != 0 {
		t.Fatalf("a new attempt kept %dms of the last one's thinking", got)
	}
	// Working that came out of the answer channel is still thinking the
	// person watched, though it is never replayed.
	b.writeAt(provider.StreamEvent{Kind: provider.StreamReasoning, Delta: "a", FromAnswer: true}, start)
	b.writeAt(provider.StreamEvent{Kind: provider.StreamReasoning, Delta: "b", FromAnswer: true}, start.Add(2*time.Second))
	if got := b.snapshot().ThinkingMS; got != 2000 {
		t.Fatalf("thinking from the answer channel = %dms, want 2000", got)
	}
}

// The thinking time rides the answer's own journal line, so the listing reads
// the same figure live and after the conversation is reopened; an answer
// with no timed thinking carries none.
func TestThinkingTimeIsKeptOnTheAnswerAcrossAReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conversation.jsonl")
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) { c.SessionFile = path })
	agent.recordAssistant(textMessage("assistant", "the suite is green"), provider.MessageReasoning{Field: "reasoning", Text: "checking", ThinkingMS: 14000}, "run-one")
	agent.recordAssistant(textMessage("assistant", "nothing to think about"), provider.MessageReasoning{}, "run-one")
	check := func(label string, entries []DisplayEntry) {
		t.Helper()
		thought := map[string]int64{}
		for _, e := range entries {
			if e.Role == "assistant" {
				thought[e.Text] = e.ThinkingMS()
			}
		}
		if got, ok := thought["the suite is green"]; !ok || got != 14000 {
			t.Fatalf("%s: thinking on the answer = %d (listed %v), want 14000", label, got, ok)
		}
		if got := thought["nothing to think about"]; got != 0 {
			t.Fatalf("%s: an answer that did not think carries %dms", label, got)
		}
	}
	check("live", agent.Transcript())
	if err := agent.Close(); err != nil {
		t.Fatal(err)
	}
	check("reopened", ReadTranscript(path).Entries)
}
