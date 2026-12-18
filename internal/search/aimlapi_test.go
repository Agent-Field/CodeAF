package search

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

const aimlapiTestKey = "FAKE-aimlapi-search-key"

// The shipped endpoint is the Toolbox's own host, and nothing else: the key
// this plug carries is an AI/ML API account key.
func TestAimlapiRunURLIsTheToolboxHost(t *testing.T) {
	parsed, err := url.Parse(aimlapiRunURL)
	if err != nil {
		t.Fatalf("parse %q: %v", aimlapiRunURL, err)
	}
	if parsed.Scheme != "https" || parsed.Host != "tools.aimlapi.com" || parsed.Path != "/v1/tools/run" {
		t.Fatalf("aimlapiRunURL = %q, want https://tools.aimlapi.com/v1/tools/run", aimlapiRunURL)
	}
}

func TestAimlapiSearchRequestShape(t *testing.T) {
	var got map[string]any
	var auth, method string
	server := serve(t, &aimlapiRunURL, func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		auth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(`{"status":"completed","is_error":false,"output":{"results":[
			{"title":"Go  net/http\nclient","url":"https://go.dev/src/net/http/client.go","snippet":"forwards\n headers","published_at":"2026-01-02"},
			{"title":"No link","url":" ","snippet":"dropped"}
		]}}`))
	})

	opts := Options{Provider: "aimlapi", AimlapiKey: aimlapiTestKey, HTTPClient: server.Client()}
	results, err := aimlapiSearch{}.Bind(opts).Search(context.Background(), "  go redirects ", 50)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if method != http.MethodPost || auth != "Bearer "+aimlapiTestKey {
		t.Errorf("request = %s with Authorization %q", method, auth)
	}
	input, _ := got["input"].(map[string]any)
	if got["tool"] != "web/search" || input["query"] != "go redirects" || input["max_results"] != float64(aimlapiMaxResults) {
		t.Errorf("request body = %v", got)
	}
	if cost, _ := got["max_cost_usd"].(float64); cost <= 0 {
		t.Errorf("request carries no spending cap: %v", got)
	}
	want := Result{Title: "Go net/http client", URL: "https://go.dev/src/net/http/client.go", Snippet: "forwards headers", Published: "2026-01-02"}
	if len(results) != 1 || results[0] != want {
		t.Fatalf("results = %+v, want [%+v]", results, want)
	}
}

func TestAimlapiFetchReturnsTheMarkdown(t *testing.T) {
	var got map[string]any
	server := serve(t, &aimlapiRunURL, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"status":"completed","is_error":false,"output":{"success":true,"markdown":"# Example\n\nBody."}}`))
	})
	opts := Options{Provider: "aimlapi", AimlapiKey: aimlapiTestKey, HTTPClient: server.Client()}
	text, err := aimlapiFetch{}.Bind(opts).Fetch(context.Background(), "https://example.com")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	input, _ := got["input"].(map[string]any)
	if got["tool"] != "context-dev/web-scrape-markdown" || input["url"] != "https://example.com" {
		t.Errorf("request body = %v", got)
	}
	if text != "# Example\n\nBody." {
		t.Fatalf("Fetch = %q", text)
	}
}

func TestAimlapiFailedRunIsAnError(t *testing.T) {
	serve(t, &aimlapiRunURL, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"failed","is_error":true,"error":{"message":"upstream timed out"}}`))
	})
	opts := Options{Provider: "aimlapi", AimlapiKey: aimlapiTestKey}
	_, err := aimlapiSearch{}.Bind(opts).Search(context.Background(), "q", 3)
	if err == nil || !strings.Contains(err.Error(), "upstream timed out") {
		t.Fatalf("Search error = %v, want the run's own message", err)
	}
}

// A redirect from the Toolbox endpoint must not carry the bearer anywhere:
// not to another host, and not even back to the same one.
func TestAimlapiKeyNeverFollowsARedirect(t *testing.T) {
	var elsewhere atomic.Int32
	var leaked atomic.Value
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
		if auth := r.Header.Get("Authorization"); auth != "" {
			leaked.Store(auth)
		}
		_, _ = w.Write([]byte(`{"status":"completed","is_error":false,"output":{"results":[]}}`))
	}))
	t.Cleanup(other.Close)
	serve(t, &aimlapiRunURL, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/v1/tools/run", http.StatusTemporaryRedirect)
	})

	opts := Options{Provider: "aimlapi", AimlapiKey: aimlapiTestKey, HTTPClient: &http.Client{}}
	_, err := aimlapiSearch{}.Bind(opts).Search(context.Background(), "q", 3)
	if err == nil {
		t.Fatal("a redirected run reported success")
	}
	if elsewhere.Load() != 0 {
		t.Fatalf("the redirect was followed %d times (Authorization %v)", elsewhere.Load(), leaked.Load())
	}
	// The caller's own client is not changed by the copy the plug sends with.
	if opts.HTTPClient.CheckRedirect != nil {
		t.Fatal("the caller's client gained a redirect policy")
	}
}

// PIN-ONLY. A key that arrived because AI/ML API is connected as a model
// provider must not move search or fetch to a paid back end.
func TestAimlapiAnswersOnlyWhenPinned(t *testing.T) {
	for _, test := range []struct {
		name                  string
		opts                  Options
		wantSearch, wantFetch string
	}{
		{"a key alone changes nothing", Options{AimlapiKey: aimlapiTestKey}, "firecrawl", "jina"},
		{"a key beside an Exa key keeps Exa", Options{AimlapiKey: aimlapiTestKey, ExaKey: "sk-test"}, "exa", "exa-fetch"},
		{"the pin moves both halves", Options{Provider: "aimlapi", AimlapiKey: aimlapiTestKey}, "aimlapi", "aimlapi"},
		{"a pin without a key still names it", Options{Provider: "aimlapi"}, "aimlapi", "aimlapi"},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider, fetcher := Resolve(test.opts)
			if provider.Name() != test.wantSearch || fetcher.Name() != test.wantFetch {
				t.Fatalf("Resolve = %s / %s, want %s / %s", provider.Name(), fetcher.Name(), test.wantSearch, test.wantFetch)
			}
		})
	}
	if _, err := (aimlapiSearch{}).Bind(Options{Provider: "aimlapi"}).Search(context.Background(), "q", 1); err != ErrNoAPIKey {
		t.Fatalf("pinned search without a key = %v, want ErrNoAPIKey", err)
	}
}

func TestAimlapiStatusSaysTheRunsArePaid(t *testing.T) {
	if got := Status(Options{Provider: "aimlapi", AimlapiKey: aimlapiTestKey}); got != "aimlapi · with your key, paid per run" {
		t.Fatalf("Status = %q", got)
	}
	if got := Status(Options{Provider: "aimlapi"}); got != "aimlapi · key not set — searches fail" {
		t.Fatalf("Status = %q", got)
	}
}
