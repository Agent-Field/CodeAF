package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// AI/ML API: a keyed plug reached only by an explicit pin. Its Toolbox runs a
// named tool for one AI/ML API key, the same key the AI/ML API model provider
// takes, and bills the run to that account. Search runs the curated
// `web/search` tool and fetch runs `context-dev/web-scrape-markdown`, which
// returns a page as Markdown.
//
// PIN-ONLY ON PURPOSE. Every run is paid, and the key is usually present
// because the person connected AI/ML API as a MODEL provider, not because they
// asked for paid search. So the plug never wins the auto ladder: it reports
// itself available only when search.provider is "aimlapi", and an unpinned
// session keeps Firecrawl for search and Jina for fetch exactly as before.
// Both halves carry the same name so one pin moves search and fetch together.
//
// OBSERVED 2026-12-08 on https://tools.aimlapi.com: POST /v1/tools/run with
// {"tool", "input", "max_cost_usd", "wait_ms"} answers 200 with
// {"status": "completed", "is_error": false, "output": ...}; web/search's output
// is {"results": [{url, title, snippet, published_at}]} and accepts
// max_results 1..20; web-scrape-markdown's is {"success", "markdown"}.

// The endpoint is a package variable so tests can point it at an httptest
// server without reaching the network.
var aimlapiRunURL = "https://tools.aimlapi.com/v1/tools/run"

const (
	aimlapiName        = "aimlapi"
	aimlapiSearchTool  = "web/search"
	aimlapiFetchTool   = "context-dev/web-scrape-markdown"
	aimlapiMaxResults  = 20
	aimlapiMaxCostUSD  = 0.05
	aimlapiMaxResponse = 8 << 20
)

func init() {
	RegisterSearch(aimlapiSearch{})
	RegisterFetch(aimlapiFetch{})
}

// aimlapiPinned is the whole availability rule: a key, and a pin naming this
// plug. Without the pin the plug is never available, so [Resolve]'s keyed rung
// passes over it however the key arrived.
func aimlapiPinned(opts Options) bool {
	return strings.TrimSpace(opts.AimlapiKey) != "" &&
		strings.EqualFold(strings.TrimSpace(opts.Provider), aimlapiName)
}

type aimlapiSearch struct{ opts Options }

func (aimlapiSearch) Name() string { return aimlapiName }

func (aimlapiSearch) Available(opts Options) bool { return aimlapiPinned(opts) }

func (aimlapiSearch) Bind(opts Options) Provider { return aimlapiSearch{opts: opts} }

type aimlapiSearchInput struct {
	Query      string `json:"query"`
	MaxResults int    `json:"max_results"`
}

type aimlapiSearchOutput struct {
	Results []struct {
		Title       string `json:"title"`
		URL         string `json:"url"`
		Snippet     string `json:"snippet"`
		PublishedAt string `json:"published_at"`
	} `json:"results"`
}

func (a aimlapiSearch) Search(ctx context.Context, query string, limit int) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("aimlapi: empty query")
	}
	if strings.TrimSpace(a.opts.AimlapiKey) == "" {
		return nil, ErrNoAPIKey
	}
	limit = clampLimit(limit)
	if limit > aimlapiMaxResults {
		limit = aimlapiMaxResults
	}
	raw, err := aimlapiRun(ctx, a.opts, aimlapiName, aimlapiSearchTool,
		aimlapiSearchInput{Query: query, MaxResults: limit}, searchTimeout)
	if err != nil {
		return nil, err
	}
	var parsed aimlapiSearchOutput
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("aimlapi: decode output: %w", err)
	}
	results := make([]Result, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		if strings.TrimSpace(r.URL) == "" {
			continue
		}
		results = append(results, Result{
			Title:     collapse(r.Title),
			URL:       strings.TrimSpace(r.URL),
			Snippet:   collapse(r.Snippet),
			Published: strings.TrimSpace(r.PublishedAt),
		})
		if len(results) == limit {
			break
		}
	}
	return results, nil
}

type aimlapiFetch struct{ opts Options }

func (aimlapiFetch) Name() string { return aimlapiName }

func (aimlapiFetch) Available(opts Options) bool { return aimlapiPinned(opts) }

func (aimlapiFetch) Bind(opts Options) Fetcher { return aimlapiFetch{opts: opts} }

type aimlapiFetchInput struct {
	URL string `json:"url"`
}

type aimlapiFetchOutput struct {
	Markdown string `json:"markdown"`
}

func (a aimlapiFetch) Fetch(ctx context.Context, url string) (string, error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return "", fmt.Errorf("aimlapi: empty url")
	}
	if strings.TrimSpace(a.opts.AimlapiKey) == "" {
		return "", ErrNoAPIKey
	}
	raw, err := aimlapiRun(ctx, a.opts, aimlapiName, aimlapiFetchTool, aimlapiFetchInput{URL: url}, fetchTimeout)
	if err != nil {
		return "", err
	}
	var parsed aimlapiFetchOutput
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("aimlapi: decode output: %w", err)
	}
	if strings.TrimSpace(parsed.Markdown) == "" {
		return "", fmt.Errorf("aimlapi: no content for %s", url)
	}
	return parsed.Markdown, nil
}

type aimlapiRunRequest struct {
	Tool       string  `json:"tool"`
	Input      any     `json:"input"`
	MaxCostUSD float64 `json:"max_cost_usd"`
	WaitMS     int64   `json:"wait_ms"`
}

type aimlapiRunResponse struct {
	Status  string          `json:"status"`
	IsError bool            `json:"is_error"`
	Output  json.RawMessage `json:"output"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// aimlapiRun is the one place the key becomes a header. The request is sent
// with a copy of the caller's client that follows no redirect: a 3xx answer is
// returned as it is and becomes an error, so the bearer is never replayed to
// whatever host a Location names.
func aimlapiRun(ctx context.Context, opts Options, plug, tool string, input any, timeout time.Duration) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	body, err := json.Marshal(aimlapiRunRequest{
		Tool: tool, Input: input, MaxCostUSD: aimlapiMaxCostUSD,
		// Ask the run to finish inside this call's own deadline, so a
		// completed run comes back in the first answer.
		WaitMS: (timeout - time.Second).Milliseconds(),
	})
	if err != nil {
		return nil, fmt.Errorf("%s: encode request: %w", plug, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, aimlapiRunURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%s: build request: %w", plug, err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(opts.AimlapiKey))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := *opts.client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", plug, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, aimlapiMaxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("%s: read response: %w", plug, err)
	}
	if len(raw) > aimlapiMaxResponse {
		return nil, fmt.Errorf("%s: response exceeds %d bytes", plug, aimlapiMaxResponse)
	}
	if resp.StatusCode != http.StatusOK {
		// 202 is a run still queued past the wait; anything else is a
		// refusal whose body says why (401 a bad key, 402 no balance).
		return nil, fmt.Errorf("%s: %s%s", plug, resp.Status, detail(raw))
	}
	var parsed aimlapiRunResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("%s: decode response: %w", plug, err)
	}
	if parsed.IsError || parsed.Status != "completed" {
		message := parsed.Status
		if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
			message = parsed.Error.Message
		}
		return nil, fmt.Errorf("%s: %s run %s", plug, tool, collapse(message))
	}
	return parsed.Output, nil
}
