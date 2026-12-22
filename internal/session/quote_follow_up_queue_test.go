package session

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// A QUEUED MESSAGE IS NOT THE QUOTED TURN'S (review of PR 3170): a follow-up
// the person queued behind a turn approved on a quote is a message of its
// own, and must not run under that turn's quote, signer check and evidence
// reader. Only a correction that fell through keeps them (followUpContext).
func TestAQueuedFollowUpDoesNotRunUnderTheQuotedTurnsApproval(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var second *provider.QuoteBudget
	completer := &scriptedCompleter{steps: []step{
		func(context.Context, []ai.Message) (*ai.Response, error) {
			close(entered)
			<-release
			return textResponse("the first answer"), nil
		},
		func(ctx context.Context, _ []ai.Message) (*ai.Response, error) {
			mu.Lock()
			second = provider.QuoteBudgetFrom(ctx)
			mu.Unlock()
			return textResponse("the second answer"), nil
		},
	}}
	agent, _ := newTestAgent(t, completer, nil)
	quote := &provider.QuoteBudget{ID: "approved-first", USD: 1}
	first, err := agent.Submit(provider.WithQuoteBudget(context.Background(), quote), "price the first answer")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the first step never started")
	}
	queued, err := agent.FollowUp("then something else")
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	collect(t, first)
	collect(t, queued)
	if completer.requests() != 2 {
		t.Fatalf("requests = %d, want 2", completer.requests())
	}
	mu.Lock()
	defer mu.Unlock()
	if second == quote {
		t.Fatal("a queued follow-up ran under the first message's approved quote")
	}
}
