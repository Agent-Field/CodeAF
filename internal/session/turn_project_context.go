package session

import (
	"context"
	"slices"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/provider"
)

type projectTaskContextKey struct{}
type privateProjectTaskContextKey struct{}

type privateProjectTaskReader func(context.Context) string

// WithProjectTaskContext adds the currently authorized project documents to
// this turn's model requests. The journal keeps only the submitted message.
func WithProjectTaskContext(ctx context.Context, text string) context.Context {
	if text == "" {
		return ctx
	}
	return context.WithValue(ctx, projectTaskContextKey{}, text)
}

// WithPrivateProjectTaskContext re-reads the current evidence before each
// primary model request of an unquoted private task turn. The reader and
// its answers are never added to the message or session history.
func WithPrivateProjectTaskContext(ctx context.Context, read func(context.Context) string) context.Context {
	if read == nil {
		return ctx
	}
	return context.WithValue(ctx, privateProjectTaskContextKey{}, privateProjectTaskReader(read))
}

func projectTaskMessages(ctx context.Context, messages []ai.Message) []ai.Message {
	text, _ := ctx.Value(projectTaskContextKey{}).(string)
	return appendProjectTaskContext(messages, text)
}

func privateProjectTaskMessages(ctx context.Context, messages []ai.Message) (context.Context, []ai.Message) {
	read, _ := ctx.Value(privateProjectTaskContextKey{}).(privateProjectTaskReader)
	if read != nil {
		if text := read(ctx); text != "" {
			return provider.WithTransientMessages(ctx), appendProjectTaskContext(messages, text)
		}
	}
	return ctx, messages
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
