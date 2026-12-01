package catalog

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// FixedChatImageTokens returns the published token count and an output
// ceiling below the cost of two images. This is catalog capability data.
func FixedChatImageTokens(model string) (imageTokens, maxOutput int) {
	if model == geminiFlashLiteImage {
		// Google documents 1,120 output tokens at this model's only
		// resolution (1K) and applies its output limit to image count.
		return 1120, 2048
	}
	return 0, 0
}

// ChatImageRates is the actual chat endpoint tariff, in USD per token.
type ChatImageRates struct {
	Provider                  string
	Prompt, Completion, Image float64
}

// ChatImageEndpointRates reads only routes advertising a completion limit.
// Image output is separately billed, so a text completion rate alone is
// insufficient to price a picture.
func ChatImageEndpointRates(ctx context.Context, options Options, model string) ([]ChatImageRates, error) {
	if normalizeBase(options.BaseURL) != DefaultBaseURL {
		return nil, &statusError{status: "no OpenRouter image chat endpoint"}
	}
	author, name, ok := strings.Cut(model, "/")
	if !ok || author == "" || name == "" || strings.Contains(name, "/") || author == "." || author == ".." || name == "." || name == ".." {
		return nil, &statusError{status: "invalid image model"}
	}
	endpoint := DefaultBaseURL + "/models/" + url.PathEscape(author) + "/" + url.PathEscape(name) + "/endpoints"
	body, err := getBounded(ctx, options, endpoint, MaxEndpointBytes)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Data struct {
			ID        string `json:"id"`
			Endpoints []struct {
				Tag        string                     `json:"tag"`
				Parameters []string                   `json:"supported_parameters"`
				Pricing    map[string]json.RawMessage `json:"pricing"`
			} `json:"endpoints"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, err
	}
	if reply.Data.ID != model || len(reply.Data.Endpoints) > MaxEndpointRows {
		return nil, &statusError{status: "unrecognized image model endpoints"}
	}
	tags := make(map[string]int, len(reply.Data.Endpoints))
	for _, row := range reply.Data.Endpoints {
		tags[row.Tag]++
	}
	var out []ChatImageRates
	for _, row := range reply.Data.Endpoints {
		if row.Tag == "" || tags[row.Tag] != 1 || !slices.Contains(row.Parameters, "max_tokens") {
			continue
		}
		prompt, okPrompt := chatImageRate(row.Pricing["prompt"])
		completion, okCompletion := chatImageRate(row.Pricing["completion"])
		image, okImage := chatImageRate(row.Pricing["image_output"])
		if okPrompt && okCompletion && okImage && knownChatImageBillables(row.Pricing) {
			cached, _ := chatImageRate(row.Pricing["input_cache_read"])
			prompt = max(prompt, cached)
			out = append(out, ChatImageRates{row.Tag, prompt, completion, image})
		}
	}
	return out, nil
}

func knownChatImageBillables(prices map[string]json.RawMessage) bool {
	for name, raw := range prices {
		switch name {
		case "prompt", "completion", "image_output", "web_search":
			// A bounded image request sends no search tools or plugins.
		case "input_cache_read":
			if _, ok := chatImageRate(raw); !ok {
				return false
			}
		case "discount":
			var discount float64
			if json.Unmarshal(raw, &discount) != nil || discount < 0 || discount > 1 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func chatImageRate(raw json.RawMessage) (float64, bool) {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return 0, false
	}
	price, err := strconv.ParseFloat(value, 64)
	return price, err == nil && price >= 0 && !math.IsInf(price, 0)
}
