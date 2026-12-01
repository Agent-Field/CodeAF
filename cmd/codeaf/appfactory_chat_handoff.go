package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func (b *appBackend) FactoryChatHandoff(ctx context.Context, id string, p appwire.FactoryJobCreateParams) (appwire.FactoryJobActed, error) {
	p, err := b.withChatHandoffCopy(id, p)
	if err != nil {
		return appwire.FactoryJobActed{}, err
	}
	return b.FactoryJobCreate(ctx, p)
}

func (b *appBackend) FactoryChatHandoffQuote(ctx context.Context, id string, p appwire.FactoryJobCreateParams) (api.ChatHandoffQuote, error) {
	var quote api.ChatHandoffQuote
	p, err := b.withChatHandoffCopy(id, p)
	if err != nil {
		return quote, err
	}
	h := b.factoryHub()
	var features api.Features
	if err := h.read(ctx, p.Factory, appFactoryFeaturesRoute, appFactorySmall, &features); err != nil {
		return quote, err
	}
	if !slices.Contains(features.Features, api.FeatureChatHandoffStart) {
		return quote, tooOldRefusal()
	}
	ctx = context.WithValue(ctx, factoryCreateClientID{}, p.ClientID)
	raw, err := h.post(ctx, p.Factory, api.ChatHandoffQuotePath, factoryCreateBody(p))
	if err != nil {
		return quote, err
	}
	if json.Unmarshal(raw, &quote) != nil || quote.ID == "" || quote.CapUSD <= 0 || quote.ExpiresAt.IsZero() {
		return api.ChatHandoffQuote{}, appwire.Errorf(appwire.CodeEngine, "the Factory did not return a readable handoff quote")
	}
	return quote, nil
}

func (b *appBackend) withChatHandoffCopy(id string, p appwire.FactoryJobCreateParams) (appwire.FactoryJobCreateParams, error) {
	var out appwire.FactoryJobCreateParams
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
	return p, nil
}
