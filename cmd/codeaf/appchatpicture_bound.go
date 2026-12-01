package main

import (
	"context"
	"strings"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const chatPictureUSDLimit = 0.25

func boundedChatPicture(model, size, aspect string, count, refs int, prompt string, rates []catalog.ChatImageRates) (provider.ChatImageLimit, *float64) {
	imageTokens, maxOutput := catalog.FixedChatImageTokens(model)
	if imageTokens == 0 || !strings.EqualFold(size, "1K") || aspect != "1:1" || count != 1 || refs != 0 {
		return provider.ChatImageLimit{}, nil
	}
	input, err := provider.QuotedPromptTokenBound([]ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: prompt}}}})
	if err != nil {
		return provider.ChatImageLimit{}, nil
	}
	var limit provider.ChatImageLimit
	var amount *float64
	for _, r := range rates {
		if r.Provider != "google-vertex/global" && r.Provider != "google-ai-studio" {
			continue
		}
		usd := float64(input)*r.Prompt + float64(imageTokens)*r.Image + float64(maxOutput)*r.Completion
		if !(usd >= 0 && usd <= chatPictureUSDLimit) {
			continue
		}
		if amount == nil || usd < *amount || usd == *amount && r.Provider < limit.Provider {
			limit = provider.ChatImageLimit{Provider: r.Provider, MaxTokens: maxOutput, USD: usd}
			amount = &usd
		}
	}
	return limit, amount
}

func (b *appBackend) quoteChatPicturePrice(model string, p appwire.ChatPictureQuoteParams, prompt string) (string, *float64, provider.ChatImageLimit) {
	if imageTokens, _ := catalog.FixedChatImageTokens(model); imageTokens != 0 {
		load := b.pictureChatRates
		if load == nil {
			load = b.openRouterChatPictureRates
		}
		ctx, cancel := context.WithTimeout(context.Background(), catalog.FetchTimeout)
		defer cancel()
		if rates, err := load(ctx, model); err == nil {
			limit, usd := boundedChatPicture(model, p.Size, p.Aspect, p.Variants, len(p.References), prompt, rates)
			if usd != nil {
				return limit.Provider, usd, limit
			}
		}
	}
	maker, usd := b.chatPicturePrice(model, p)
	return maker, usd, provider.ChatImageLimit{}
}

func (b *appBackend) openRouterChatPictureRates(ctx context.Context, model string) ([]catalog.ChatImageRates, error) {
	opts, err := b.pictureCatalogOptions()
	if err != nil {
		return nil, err
	}
	return catalog.ChatImageEndpointRates(ctx, opts, model)
}
