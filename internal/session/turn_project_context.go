package session

import (
	"context"
	"slices"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

type projectTaskContextKey struct{}

// WithProjectTaskContext adds the currently authorized project documents to
// this turn's model requests. The journal keeps only the submitted message.
func WithProjectTaskContext(ctx context.Context, text string) context.Context {
	if text == "" {
		return ctx
	}
	return context.WithValue(ctx, projectTaskContextKey{}, text)
}

func projectTaskMessages(ctx context.Context, messages []ai.Message) []ai.Message {
	text, _ := ctx.Value(projectTaskContextKey{}).(string)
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
