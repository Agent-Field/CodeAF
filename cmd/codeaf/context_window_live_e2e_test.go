//go:build e2e

package main

import (
	"os"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func TestLiveLongContextUsesCatalogWindow(t *testing.T) {
	if os.Getenv(liveFactoryOptIn) != "1" {
		t.Skip("opt in to a bounded OpenRouter request")
	}
	if liveFactoryKey == "" {
		t.Fatal("no configured OpenRouter credential")
	}
	recorder := newLiveRecorder(t, config.DefaultBaseURL)
	models := catalog.Load(t.Context(), catalog.Options{BaseURL: recorder.server.URL, Dir: t.TempDir(), NoDedicatedMedia: true})
	defer models.Close()
	window := models.ContextLength(liveFactoryModel)
	if window < 20_000 {
		t.Fatalf("catalog context window = %d", window)
	}
	client, err := provider.NewClient(provider.Config{APIKey: liveFactoryKey, BaseURL: recorder.server.URL, Model: liveFactoryModel})
	if err != nil {
		t.Fatal(err)
	}
	prompt := "Reply with the single word received. The following lines are synthetic padding.\n" +
		strings.Repeat("Synthetic report row: all operations are routine and there are no findings.\n", 900)
	ctx := provider.WithContextBudget(t.Context(), provider.ContextBudget{Window: window, Reserve: 256})
	reply, err := client.CompleteWithMessages(ctx, []ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: prompt}}}}, ai.WithMaxTokens(256))
	if err != nil || reply == nil {
		t.Fatalf("long request failed: %v", err)
	}
	assertLiveRecorder(t, recorder)
	t.Logf("%s accepted a long request with catalog window %d", liveFactoryModel, window)
}
