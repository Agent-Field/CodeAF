package serve

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/modelsource"
)

// The join preview says whose model access a project's agents use, and only
// to a link that matched: "member" before the operator hands the server a
// key, "organization" once the server runs agents with it. The key never
// rides along, and an unmatched link learns nothing.
func TestJoinPreviewSaysWhoseModelAccessAgentsUse(t *testing.T) {
	f := peopleV2Setup(t, api.FactoryTeam)
	f.h.config.WorkstreamAgent = func(context.Context, AgentTurn) (AgentTurnEnd, error) { return AgentTurnEnd{}, nil }
	var created struct {
		Link api.AccessLink `json:"link"`
	}
	f.request(t, "POST", "/v1/access/links", "operator-secret", api.CreateAccessLink{Login: "priya", ExpiresAt: f.now.Add(time.Hour)}, 201, &created)

	_, before := joinLinkRequest(t, f.h, "GET", created.Link.URL, "", nil)
	if before.Factory.ModelAccess != api.ModelAccessMember {
		t.Fatalf("no organization key yet: model_access = %q, want %q", before.Factory.ModelAccess, api.ModelAccessMember)
	}

	const key = "sk-or-fixture-model-key-1234"
	if _, err := f.st.SetOrgKey(modelsource.DefaultID, key, "owner", ""); err != nil {
		t.Fatal(err)
	}
	if f.h.agentRunner() != factory.AgentRunnerServer {
		t.Fatalf("a key with no saved choice runs agents on the server")
	}
	w, after := joinLinkRequest(t, f.h, "GET", created.Link.URL, "", nil)
	if after.Factory.ModelAccess != api.ModelAccessOrganization {
		t.Fatalf("server runs agents with the organization's key: model_access = %q", after.Factory.ModelAccess)
	}
	if strings.Contains(w.Body.String(), key) || strings.Contains(w.Body.String(), "1234") {
		t.Fatalf("preview leaked the key: %s", w.Body)
	}

	bogus := "codeaf://factory/join?" + url.Values{"url": {"https://factory.test"}}.Encode() + "#token=nope"
	_, none := joinLinkRequest(t, f.h, "GET", bogus, "", nil)
	if none.Factory.ModelAccess != "" {
		t.Fatalf("unmatched link learned the policy: %+v", none.Factory)
	}
}
