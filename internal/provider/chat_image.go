package provider

import (
	"bytes"
	"context"
	"encoding/json"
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

const boundedChatImagePath = "/chat/completions"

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
		ImageResponse
		Choices []struct {
			Message struct {
				Images []struct {
					URL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				} `json:"images"`
			} `json:"message"`
		} `json:"choices"`
	}
	headers, err := c.postJSON(ctx, boundedChatImagePath, request, &reply, r.Model)
	out := &ImageResponse{Usage: reply.Usage}
	out.Usage = mediaUsageWithHeaders(out.Usage, headers)
	if err != nil {
		return out, err
	}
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

// readChatImageUsage recovers a complete top-level receipt before a damaged
// trailing field. A nested usage object is never a billing receipt.
func readChatImageUsage(payload []byte) *ai.Usage {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil
		}
		if key == "usage" {
			var usage ai.Usage
			_ = decoder.Decode(&usage)
			if confirmedQuotedUsage(&usage) {
				return &usage
			}
			return nil
		}
		var ignored json.RawMessage
		if decoder.Decode(&ignored) != nil {
			return nil
		}
	}
	return nil
}
