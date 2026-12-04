package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strings"
	"sync"
	"time"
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
	if len(entries) == 0 && strings.HasPrefix(id, "~") {
		// A floating id ("~vendor/model-latest") lists no endpoints of its own:
		// it is served, and charged, as the model it points at (owner,
		// 2026-12-04: every Afi reply on one failed "no enforceable quote ceiling").
		if target, ok := aliasTargetOf(ctx, opts, id); ok {
			return TextEndpointRates(ctx, opts, target)
		}
	}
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

// aliasTargetTTL is how long a floating id's target is trusted before the
// model list is read again: the router moves "-latest" ids on new releases.
const aliasTargetTTL = time.Hour

var aliasTargets sync.Map // base URL + " " + id -> aliasTarget

type aliasTarget struct {
	id string
	at time.Time
}

// aliasTargetOf reads where a floating id points from the router's model
// list, which names it (alias_target.slug) where the id's own endpoint
// listing does not. A target that floats again is not followed.
func aliasTargetOf(ctx context.Context, opts Options, id string) (string, bool) {
	key := strings.TrimRight(opts.BaseURL, "/") + " " + id
	if hit, ok := aliasTargets.Load(key); ok && time.Since(hit.(aliasTarget).at) < aliasTargetTTL {
		return hit.(aliasTarget).id, true
	}
	models, err := fetch(ctx, opts)
	if err != nil {
		return "", false
	}
	for _, m := range models {
		if m.ID != id {
			continue
		}
		target := strings.TrimSpace(m.AliasTarget)
		if target == "" || target == id || strings.HasPrefix(target, "~") {
			return "", false
		}
		aliasTargets.Store(key, aliasTarget{id: target, at: time.Now()})
		return target, true
	}
	return "", false
}
