package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/session"
)

// A factory AI call asked on a floating alias is filed under the model the
// provider resolved it to, keeps the alias beside it, and is still priced by
// the alias the catalog lists when the provider sent no cost.
func TestAFactoryCallOnAnAliasIsFiledResolvedAndPricedByTheAlias(t *testing.T) {
	const alias, resolved = "~deepseek/deepseek-v4-flash-latest", "deepseek/deepseek-v4-flash-0731"
	t.Setenv(home.EnvVar, t.TempDir())
	listing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"deepseek/deepseek-v4-flash-latest","name":"Flash","architecture":{"input_modalities":["text"],"output_modalities":["text"]},"pricing":{"prompt":"0.000001","completion":"0.000002"}}]}`)
	}))
	t.Cleanup(listing.Close)
	settings := config.Config{Model: alias, Models: catalog.Load(t.Context(), catalog.Options{BaseURL: listing.URL, Dir: t.TempDir(), HTTPClient: listing.Client(), NoDedicatedMedia: true})}

	_, record := factoryAIAccounting(t.Context(), settings, alias, "fixture", nil)
	usd := record(&ai.Response{Model: resolved, Usage: &ai.Usage{PromptTokens: 1000, CompletionTokens: 500}})
	session.FlushUsage()

	lines, err := session.ReadUsage(session.UsageLedgerPath(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 {
		t.Fatalf("got %d rows, want 1: %+v", len(lines), lines)
	}
	if got := lines[0]; got.Model != resolved || got.ModelRequested != alias {
		t.Fatalf("row names model %q requested %q, want %q and %q", got.Model, got.ModelRequested, resolved, alias)
	}
	if want := 1000*0.000001 + 500*0.000002; usd != want || lines[0].USD != want {
		t.Fatalf("priced %v (row %v), want %v from the alias's tariff", usd, lines[0].USD, want)
	}
}
