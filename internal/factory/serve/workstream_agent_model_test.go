package serve

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// THE COMPOSER SAYS WHAT WILL ANSWER. A person who can talk to a project's
// agent on the server reads the model its ordinary messages run on, and the
// effort when the configured model names one. When a laptop answers instead,
// the server does not know that laptop's model and says nothing.
func TestServerAgentReadNamesItsModelAndEffort(t *testing.T) {
	o := newWSOrg(t)
	webhook, _, _, _ := o.orgScene(t)
	o.serverMode(t, func(context.Context, AgentTurn) (AgentTurnEnd, error) { return AgentTurnEnd{}, nil })
	var asked string
	o.h.config.WorkstreamAgentModel = func(profile string) string {
		asked = profile
		return "deepseek/deepseek-v4.1-flash:high"
	}
	var got api.WorkstreamAgent
	o.do(t, "abir", "GET", "/v1/workstreams/"+webhook.ID+"/agent", -1, nil, 200, &got)
	if got.Model != "deepseek/deepseek-v4.1-flash" || got.Effort != "high" {
		t.Fatalf("model %q effort %q", got.Model, got.Effort)
	}
	if asked == "" {
		t.Fatal("the model was resolved without the conversation's own profile")
	}

	o.h.config.WorkstreamAgentModel = func(string) string { return "deepseek/deepseek-v4.1-flash" }
	got = api.WorkstreamAgent{}
	o.do(t, "abir", "GET", "/v1/workstreams/"+webhook.ID+"/agent", -1, nil, 200, &got)
	if got.Model != "deepseek/deepseek-v4.1-flash" || got.Effort != "" {
		t.Fatalf("no effort named, read model %q effort %q", got.Model, got.Effort)
	}

	driver := "driver"
	o.do(t, "owner", "PATCH", "/v1/settings", -1, api.PatchFactorySettings{AgentRunner: &driver}, 200, nil)
	got = api.WorkstreamAgent{}
	o.do(t, "abir", "GET", "/v1/workstreams/"+webhook.ID+"/agent", -1, nil, 200, &got)
	if got.Model != "" || got.Effort != "" {
		t.Fatalf("a laptop answers, yet the server named %q %q", got.Model, got.Effort)
	}
}
