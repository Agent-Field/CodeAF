package main

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
)

func (b *appBackend) FactoryChatHandoff(ctx context.Context, id string, p appwire.FactoryJobCreateParams) (appwire.FactoryJobActed, error) {
	var out appwire.FactoryJobActed
	title, lines, err := b.localConversationCopy(id)
	if err != nil {
		return out, err
	}
	if strings.TrimSpace(title) == "" {
		return out, appwire.Errorf(appwire.CodeConflict, "name the conversation before handing it off")
	}
	var text strings.Builder
	if strings.TrimSpace(p.Text) != "" {
		text.WriteString(p.Text)
		text.WriteString("\n\n")
	}
	text.WriteString("Conversation context:\n")
	total := utf8.RuneCountInString(text.String())
	for _, line := range lines {
		total += len(line.Kind) + 4 + utf8.RuneCountInString(line.Text)
		if total > appwire.MaxFactoryJobText {
			return out, appwire.Errorf(appwire.CodeTooLarge, "the conversation exceeds the Factory job text limit")
		}
		text.WriteString("\n" + line.Kind + ": " + line.Text + "\n")
	}
	p.Text = text.String()
	p.Handoff = &factory.SourceRef{Kind: "agent", ID: id, Title: title}
	return b.FactoryJobCreate(ctx, p)
}
