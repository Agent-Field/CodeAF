//go:build e2e

package main

import (
	"os"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
)

func TestLiveQuotedRecallUsesDeepSeekFlash1017(t *testing.T) {
	if os.Getenv(liveFactoryOptIn) != "1" {
		t.Skip("opt in to the priced OpenRouter check")
	}
	if liveFactoryKey == "" {
		t.Fatal("no configured OpenRouter credential")
	}
	const model = "deepseek/deepseek-v4.1-flash-1017"
	b := setUpQuotedRecall(t, config.DefaultBaseURL, liveFactoryKey, model)
	p := appwire.RecallRequest{Question: "Which port does the relay use?", Scope: appwire.RecallScope{Space: "personal", Pages: []string{"relay"}}}
	out, err := callQuotedRecall(t, b, "knowledge.recall_estimate", p)
	if err != nil {
		t.Fatal(err)
	}
	q := out.(*appwire.RecallEstimate)
	if q.USD <= 0 || q.Model != model {
		t.Fatalf("unexpected quote: %+v", q)
	}
	out, err = callQuotedRecall(t, b, "knowledge.recall", appwire.RecallApproval{RecallRequest: p, Quote: q.Quote, Approve: true})
	if err != nil {
		t.Fatal(err)
	}
	answer := out.(*appwire.RecallResult)
	if answer.Model != model || answer.Abstain || !strings.Contains(answer.Answer, "8443") || len(answer.Citations) == 0 {
		t.Fatalf("unexpected answer: %+v", answer)
	}
	t.Logf("%s answered with a verified citation after a $%.6f quote", answer.Model, q.USD)
}
