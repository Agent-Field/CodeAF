//go:build e2e

package serve

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func TestLiveOrganizationRecallUsesDeepSeekFlash1017(t *testing.T) {
	if os.Getenv("CODEAF_LIVE_FACTORY") != "1" {
		t.Skip("opt in to the priced OpenRouter check")
	}
	profile := config.ProfileDir()
	if profile == "" {
		profile = home.InheritedDir()
	}
	key := config.APIKeyAt(profile)
	if key == "" {
		t.Fatal("no configured OpenRouter credential")
	}
	const model = "deepseek/deepseek-v4.1-flash-1017"
	o := newWSOrg(t)
	if _, err := o.st.SetOrgKey("openrouter", key, "owner", o.h.clock().Format(time.RFC3339Nano)); err != nil {
		t.Fatal("could not configure the fixture's model credential")
	}
	o.h.config.OrgRecallModel = func(ctx context.Context, k string) (provider.Config, catalog.TextRates, error) {
		opts := catalog.Options{BaseURL: config.DefaultBaseURL, APIKey: k}
		rates, err := catalog.TextEndpointRates(ctx, opts, model)
		cfg := config.Config{APIKey: k, BaseURL: opts.BaseURL, Model: model}
		return cfg.ClientConfig(model), rates, err
	}
	var relay api.OrgLibraryPage
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{Title: "Relay", Body: "## Port\nThe relay uses port 8443."}, 201, &relay)
	p := knowledge.RecallRequest{Question: "Which port does the relay use?", Scope: knowledge.RecallScope{Space: "organization", Pages: []string{relay.ID}}}
	var quote knowledge.RecallEstimate
	o.do(t, "santosh", "POST", "/v1/library/recall/estimate", -1, p, 200, &quote)
	if quote.Model != model || quote.USD <= 0 {
		t.Fatalf("unexpected estimate: %+v", quote)
	}
	var answer knowledge.RecallResult
	o.do(t, "santosh", "POST", "/v1/library/recall", -1, knowledge.RecallApproval{RecallRequest: p, Quote: quote.Quote, Approve: true}, 200, &answer)
	if answer.Model != model || answer.Abstain || !strings.Contains(answer.Answer, "8443") || len(answer.Citations) == 0 {
		t.Fatalf("unexpected answer: %+v", answer)
	}
	t.Logf("%s answered with a verified citation after a $%.6f quote", answer.Model, quote.USD)
}
