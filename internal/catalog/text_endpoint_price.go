package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/roles"
)

// TextRates are published US dollar rates per input token, output token, and
// request. Input includes any higher published rate for cache tokens.
type TextRates struct {
	Prompt, Input, Output, Request float64
}

// TextEndpointRates reads the highest rates on an OpenRouter-style endpoint
// listing, including any scheduled pricing overrides. A model list can show
// a low published price even when this account is routed to a costlier lane.
func TextEndpointRates(ctx context.Context, opts Options, id string) (TextRates, error) {
	segments := strings.Split(id, "/")
	if len(segments) != 2 {
		return TextRates{}, errors.New("model catalog: not a router model id")
	}
	for i, s := range segments {
		if s == "" || s == "." || s == ".." || len(s) > 128 || strings.ContainsAny(s, "?#\\") {
			return TextRates{}, errors.New("model catalog: not a router model id")
		}
		segments[i] = url.PathEscape(s)
	}
	endpoint := strings.TrimRight(opts.BaseURL, "/") + "/models/" + strings.Join(segments, "/") + "/endpoints"
	body, err := getBounded(ctx, opts, endpoint, MaxEndpointBytes)
	if err != nil {
		return TextRates{}, err
	}
	var envelope struct {
		Data struct {
			Endpoints []struct {
				Pricing map[string]json.RawMessage `json:"pricing"`
			} `json:"endpoints"`
		} `json:"data"`
	}
	if err = json.Unmarshal(body, &envelope); err != nil {
		return TextRates{}, err
	}
	entries := envelope.Data.Endpoints
	const maxTextEndpointRows = 256
	if len(entries) == 0 || len(entries) > maxTextEndpointRows {
		return TextRates{}, errors.New("model catalog: missing or oversized endpoint rates")
	}
	var top TextRates
	for _, entry := range entries {
		if _, ok := textRate(entry.Pricing["prompt"]); !ok {
			return TextRates{}, errors.New("model catalog: endpoint input price is unknown")
		}
		if _, ok := textRate(entry.Pricing["completion"]); !ok {
			return TextRates{}, errors.New("model catalog: endpoint output price is unknown")
		}
		top.add(entry.Pricing)
		if overrides := entry.Pricing["overrides"]; len(overrides) > 0 {
			var periods []map[string]json.RawMessage
			if err = json.Unmarshal(overrides, &periods); err != nil {
				return TextRates{}, err
			}
			for _, period := range periods {
				top.add(period)
			}
		}
	}
	return top, nil
}

func (r *TextRates) add(fields map[string]json.RawMessage) {
	if rate, ok := textRate(fields["prompt"]); ok {
		r.Prompt = max(r.Prompt, rate)
	}
	for _, key := range []string{"prompt", "input_cache_read", "input_cache_write", "input_cache_write_1h"} {
		if rate, ok := textRate(fields[key]); ok {
			r.Input = max(r.Input, rate)
		}
	}
	if rate, ok := textRate(fields["completion"]); ok {
		r.Output = max(r.Output, rate)
	}
	if rate, ok := textRate(fields["request"]); ok {
		r.Request = max(r.Request, rate)
	}
}

func textRate(raw json.RawMessage) (float64, bool) {
	rate, ok := rawNumber(raw)
	return rate, ok && rate >= 0 && !math.IsNaN(rate) && !math.IsInf(rate, 0)
}

// PricedID is the id whose endpoint listing publishes modelID's rates.
//
// A floating alias has no endpoints of its own: the router answers its
// endpoint listing with an empty list, so [TextEndpointRates] on the alias can
// never price it. Its rates are its alias target's, the same one hop
// [Catalog.Servable] takes, and a variant suffix the alias carries (":tee")
// stays on the target, because a variant is priced on its own lane.
//
// Every other id comes back as written, and so does an alias this catalog
// cannot resolve (no row, no target, rows not landed yet): its listing is
// still empty and it is still refused, never priced as some other model. It
// never waits.
func (c *Catalog) PricedID(modelID string) string {
	resolved := c.rowsNow()
	if resolved == nil {
		return modelID
	}
	model, ok := resolved.byID[normalizeID(modelID)]
	if !ok {
		return modelID
	}
	target := strings.TrimSpace(model.AliasTarget)
	if target == "" {
		return modelID
	}
	base, _ := roles.SplitEffort(modelID)
	if at := strings.LastIndex(base, ":"); at > 0 && !strings.Contains(target, ":") {
		target += base[at:]
	}
	return target
}
