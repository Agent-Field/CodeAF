package session

import (
	"context"
	"crypto/sha256"
	"slices"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/provider"
)

type projectTaskContextKey struct{}
type privateProjectTaskContextKey struct{}
type projectTaskEvidenceTurnKey struct{}

type privateProjectTaskReader func(context.Context) string

// A turn's completed tool calls reuse their continuation while the same
// evidence is readable. Hidden reasoning is kept only here, outside the journal.
type projectTaskEvidenceTurn struct {
	evidence     [sha256.Size]byte
	continuation map[string]provider.MessageReasoning
}

func startProjectTaskEvidenceTurn(ctx context.Context) context.Context {
	if ctx.Value(projectTaskContextKey{}) == nil && ctx.Value(privateProjectTaskContextKey{}) == nil {
		return ctx
	}
	return context.WithValue(ctx, projectTaskEvidenceTurnKey{}, &projectTaskEvidenceTurn{
		continuation: make(map[string]provider.MessageReasoning),
	})
}

// WithProjectTaskContext adds the currently authorized project documents to
// this turn's model requests. The journal keeps only the submitted message.
func WithProjectTaskContext(ctx context.Context, text string) context.Context {
	if text == "" {
		return ctx
	}
	return context.WithValue(ctx, projectTaskContextKey{}, text)
}

// WithPrivateProjectTaskContext re-reads the current evidence before each
// primary model request of a private or quoted task turn. The reader and
// its answers are never added to the message or session history.
func WithPrivateProjectTaskContext(ctx context.Context, read func(context.Context) string) context.Context {
	if read == nil {
		return ctx
	}
	return context.WithValue(ctx, privateProjectTaskContextKey{}, privateProjectTaskReader(read))
}

func projectTaskMessages(ctx context.Context, messages []ai.Message) (context.Context, []ai.Message, func(*ai.Response, string)) {
	text, _ := ctx.Value(projectTaskContextKey{}).(string)
	read, _ := ctx.Value(privateProjectTaskContextKey{}).(privateProjectTaskReader)
	if read != nil {
		current := read(ctx)
		text += current
		if current != "" {
			ctx = provider.WithRequestAttemptCheck(ctx, func(ctx context.Context) error {
				if read(ctx) != current {
					return provider.ErrRequestEvidenceChanged
				}
				return nil
			})
		}
	}
	turn, _ := ctx.Value(projectTaskEvidenceTurnKey{}).(*projectTaskEvidenceTurn)
	if text == "" {
		if turn != nil {
			clear(turn.continuation)
		}
		return ctx, messages, nil
	}
	messages = appendProjectTaskContext(messages, text)
	if turn == nil {
		return provider.WithTransientMessages(ctx), messages, nil
	}
	evidence := sha256.Sum256([]byte(text))
	if evidence != turn.evidence {
		clear(turn.continuation)
		turn.evidence = evidence
	}
	if len(turn.continuation) > 0 {
		carried := make([]provider.MessageReasoning, len(messages))
		copy(carried, provider.MessageReasoningFrom(ctx))
		for index, message := range messages {
			if calls := message.ToolCalls; message.Role == "assistant" && len(calls) > 0 {
				if reason, ok := turn.continuation[calls[0].ID]; ok {
					carried[index] = reason
				}
			}
		}
		ctx = provider.WithMessageReasoning(ctx, carried)
	}
	buffer := &reasoningBuffer{}
	ctx = provider.WithTransientReasoningObserver(ctx, func(event provider.StreamEvent) {
		if event.Kind == provider.StreamReplaced {
			buffer.reset()
			return
		}
		buffer.write(event)
	})
	return ctx, messages, func(response *ai.Response, model string) {
		if response == nil || ctx.Err() != nil {
			return
		}
		calls := response.ToolCalls()
		if len(calls) > 0 && calls[0].ID != "" {
			buffer.model = model
			reason := buffer.snapshot()
			if reason.Text != "" || len(reason.Details) > 0 {
				turn.continuation[calls[0].ID] = reason
			}
		}
	}
}

func appendProjectTaskContext(messages []ai.Message, text string) []ai.Message {
	if text == "" {
		return messages
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			out := slices.Clone(messages)
			out[i].Content = append(slices.Clone(messages[i].Content), ai.ContentPart{Type: "text", Text: text})
			return out
		}
	}
	return messages
}
