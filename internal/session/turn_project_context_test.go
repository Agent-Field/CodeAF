package session

import (
	"context"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

func TestProjectTaskContextIsNotReplayedFromChatHistory(t *testing.T) {
	const reference = "Keep installation optional."
	client := &scriptedCompleter{steps: []step{
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("First reply."), nil },
		func(context.Context, []ai.Message) (*ai.Response, error) { return textResponse("Next reply."), nil },
	}}
	agent, _ := newTestAgent(t, client, nil)
	send := func(ctx context.Context, words string) {
		t.Helper()
		events, err := agent.Submit(ctx, words)
		if err != nil {
			t.Fatal(err)
		}
		collect(t, events)
	}
	send(WithProjectTaskContext(watchedContext(agent), reference), "Start work.")
	send(watchedContext(agent), "Keep going.")
	words := func(index int) string {
		t.Helper()
		var out strings.Builder
		for _, message := range client.request(index) {
			for _, part := range message.Content {
				out.WriteString(part.Text)
				out.WriteByte('\n')
			}
		}
		return out.String()
	}
	if first := words(0); !strings.Contains(first, reference) {
		t.Fatalf("first model request omitted the context: %q", first)
	}
	if later := words(1); strings.Contains(later, reference) || !strings.Contains(later, "Start work.") || !strings.Contains(later, "First reply.") || !strings.Contains(later, "Keep going.") {
		t.Fatalf("second model request replayed the context or lost the conversation: %q", later)
	}
}
