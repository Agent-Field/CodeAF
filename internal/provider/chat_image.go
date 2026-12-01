package provider

import (
	"context"
	"errors"
	"strings"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

// ChatImageLimit is the quote-bound route and completion token ceiling.
type ChatImageLimit struct {
	Provider  string
	MaxTokens int
	USD       float64
}

func (c *MediaClient) generateBoundedChatImage(ctx context.Context, r ImageRequest) (*ImageResponse, error) {
	limit := r.ChatLimit
	if limit.Provider == "" || limit.MaxTokens <= 0 || !finiteNonnegative(limit.USD) ||
		r.N != 1 || len(r.InputReferences) != 0 || r.Resolution == "" || r.AspectRatio == "" {
		return nil, errors.New("a bounded image needs a pinned route, one image and a fixed resolution")
	}
	r.PinMaker(limit.Provider)
	request := map[string]any{
		"model": r.Model, "provider": r.Provider, "max_tokens": limit.MaxTokens,
		"modalities": []string{"image"}, "n": 1,
		"messages":     []map[string]string{{"role": "user", "content": r.Prompt}},
		"image_config": map[string]string{"image_size": r.Resolution, "aspect_ratio": r.AspectRatio},
	}
	var reply struct {
		Choices []struct {
			Message struct {
				Images []struct {
					URL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				} `json:"images"`
			} `json:"message"`
		} `json:"choices"`
		Usage *ai.Usage `json:"usage"`
	}
	headers, err := c.postJSON(ctx, "/chat/completions", request, &reply, r.Model)
	if err != nil {
		return nil, err
	}
	out := &ImageResponse{Usage: mediaUsageWithHeaders(reply.Usage, headers)}
	if out.Usage == nil || out.Usage.Cost == nil || !finiteNonnegative(*out.Usage.Cost) {
		return out, errors.New("the provider did not confirm the image charge")
	}
	if *out.Usage.Cost > limit.USD {
		return out, errors.New("the provider charge exceeded the image quote")
	}
	if len(reply.Choices) != 1 || len(reply.Choices[0].Message.Images) != 1 {
		return out, errors.New("the provider did not return exactly one image")
	}
	uri := reply.Choices[0].Message.Images[0].URL.URL
	meta, data, ok := strings.Cut(uri, ";base64,")
	if !ok || !strings.HasPrefix(meta, "data:image/") || data == "" {
		return out, errors.New("the provider did not return an inline image")
	}
	out.Data = []GeneratedImage{{Base64: data, MediaType: strings.TrimPrefix(meta, "data:")}}
	return out, nil
}
