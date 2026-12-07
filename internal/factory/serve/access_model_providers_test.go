package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A matched invite link's preview names the providers the organization holds
// a model key for, and never a key or its last characters; an unmatched link
// learns nothing.
func TestAccessPreviewNamesOrgModelProviders(t *testing.T) {
	f, _ := linkFixture(t)
	if f.h.config.Store == nil {
		t.Skip("fixture has no store")
	}
	f.request(t, "PUT", "/v1/org/keys/openrouter", "operator-secret", map[string]string{"key": "sk-or-secret-tail9876"}, 200, nil)
	made, _ := f.makeLink(t, api.CreateAccessLink{MaxUses: 2})
	_, out := joinLinkRequest(t, f.h, "POST", made.URL, "check", nil)
	if len(out.Factory.ModelProviders) != 1 || out.Factory.ModelProviders[0] != "openrouter" {
		t.Fatalf("model_providers = %v", out.Factory.ModelProviders)
	}
	_, bad := joinLinkRequest(t, f.h, "POST", made.URL+"x", "check", nil)
	if len(bad.Factory.ModelProviders) != 0 {
		t.Fatalf("an unmatched link learned providers: %v", bad.Factory.ModelProviders)
	}
}
