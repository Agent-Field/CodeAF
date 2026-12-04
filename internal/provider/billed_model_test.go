package provider

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// aliasServer answers a floating alias with the concrete model the router
// resolved it to, as OpenRouter does in the response body and stream chunks.
func aliasServer(t *testing.T, resolved string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"g-1","model":%q,"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"done"}}],"usage":{"prompt_tokens":11,"completion_tokens":5,"total_tokens":16,"cost":0.02}}`, resolved)
	}))
	t.Cleanup(server.Close)
	return server
}

// TestABilledCallNamesTheResolvedModelAndKeepsTheAlias: a call asked on a
// floating alias is billed under the concrete model the provider served, and
// the alias rides beside it as what was asked for.
func TestABilledCallNamesTheResolvedModelAndKeepsTheAlias(t *testing.T) {
	const alias, resolved = "~deepseek/deepseek-v4-flash-latest", "deepseek/deepseek-v4-flash-0731"
	server := aliasServer(t, resolved)
	client, err := NewClient(Config{APIKey: "k", BaseURL: server.URL, Model: alias, HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, _, billed := billingProbe(t.Context())
	if _, err := client.CompleteWithMessages(ctx, userMessages("hello")); err != nil {
		t.Fatal(err)
	}
	got := billed()
	if len(got) != 1 || got[0].Model != resolved || got[0].Requested != alias {
		t.Fatalf("billed = %+v, want model %q requested %q", got, resolved, alias)
	}
}

// TestABilledCallWithNoNamedModelFallsBackToTheAsk: a provider that names no
// model leaves the row under the model that was asked for.
func TestABilledCallWithNoNamedModelFallsBackToTheAsk(t *testing.T) {
	const asked = "vendor/plain"
	server := aliasServer(t, "")
	client, err := NewClient(Config{APIKey: "k", BaseURL: server.URL, Model: asked, HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, _, billed := billingProbe(t.Context())
	if _, err := client.CompleteWithMessages(ctx, userMessages("hello")); err != nil {
		t.Fatal(err)
	}
	got := billed()
	if len(got) != 1 || got[0].Model != asked || got[0].Requested != asked {
		t.Fatalf("billed = %+v, want model and requested %q", got, asked)
	}
}

func TestResolvedFromIsTheAskOnlyWhenItDiffers(t *testing.T) {
	for _, tc := range []struct{ model, requested, want string }{
		{"deepseek/deepseek-v4-flash-0731", "~deepseek/deepseek-v4-flash-latest", "~deepseek/deepseek-v4-flash-latest"},
		{"vendor/plain", "vendor/plain", ""},
		{"vendor/plain", "", ""},
	} {
		if got := (Billed{Model: tc.model, Requested: tc.requested}).ResolvedFrom(); got != tc.want {
			t.Fatalf("ResolvedFrom(%q, %q) = %q, want %q", tc.model, tc.requested, got, tc.want)
		}
	}
}
