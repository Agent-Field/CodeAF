package serve

import (
	"net/http"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
)

// AN ORGANIZATION'S SERVER SAYS WHICH OF THE NEWER ROUTES IT ANSWERS, in GET
// /v1/features, by the word an engine says in hello for the same methods: a
// client attached to an older server reads the list and does not offer what
// that server lacks. A canvas command line is said only where canvas-core
// runs, and a Factory on one person's computer says none of them.
func TestAnOrganizationListsItsActivityAppearanceAndCanvasCommandWords(t *testing.T) {
	org := newWSOrg(t)
	var got api.Features
	org.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	for _, word := range []string{api.FeatureOrgActivity, api.FeatureOrgProfileAppearance} {
		if !slices.Contains(got.Features, word) {
			t.Errorf("an organization did not list %q: %v", word, got.Features)
		}
	}
	// A canvas command line, and an answer to a comment through it, need canvas-core.
	for _, word := range []string{api.FeatureOrgCanvasCommand, api.FeatureOrgCanvasReply} {
		if slices.Contains(got.Features, word) {
			t.Errorf("a server without canvas-core listed %q", word)
		}
	}
	org.h.config.Canvas = canvasrpc.New("canvas", org.st.CanvasRoot())
	org.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	for _, word := range []string{api.FeatureOrgCanvasCommand, api.FeatureOrgCanvasReply} {
		if !slices.Contains(got.Features, word) {
			t.Errorf("a server with canvas-core did not list %q: %v", word, got.Features)
		}
	}

	solo := peopleV2Setup(t, api.FactorySolo)
	got = api.Features{}
	solo.request(t, http.MethodGet, "/v1/features", "operator-secret", nil, 200, &got)
	for _, word := range []string{api.FeatureOrgActivity, api.FeatureOrgProfileAppearance, api.FeatureOrgCanvasCommand, api.FeatureOrgCanvasReply} {
		if slices.Contains(got.Features, word) {
			t.Errorf("a Factory on one computer listed %q: %v", word, got.Features)
		}
	}
}

// WHO PAYS FOR A CHAT AND THE PROJECT A HOSTED CHAT IS FILED IN ARE LISTED
// TOO, by the engine's hello words. The payer is any organization's; a chat
// is filed in a project only where chats run on the organization's server.
func TestAnOrganizationListsItsChatPayerAndHostedProjectWords(t *testing.T) {
	plain := newWSOrg(t)
	var got api.Features
	plain.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	if !slices.Contains(got.Features, api.FeatureOrgChatPayer) {
		t.Errorf("an organization did not list %q: %v", api.FeatureOrgChatPayer, got.Features)
	}
	if slices.Contains(got.Features, api.FeatureOrgCodingChatProject) {
		t.Errorf("a server that runs no chats listed %q", api.FeatureOrgCodingChatProject)
	}
	hosted := newHostedRig(t)
	got = api.Features{}
	hosted.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	for _, word := range []string{api.FeatureOrgChatPayer, api.FeatureOrgCodingChatProject} {
		if !slices.Contains(got.Features, word) {
			t.Errorf("a server that runs chats did not list %q: %v", word, got.Features)
		}
	}
	solo := peopleV2Setup(t, api.FactorySolo)
	got = api.Features{}
	solo.request(t, http.MethodGet, "/v1/features", "operator-secret", nil, 200, &got)
	for _, word := range []string{api.FeatureOrgChatPayer, api.FeatureOrgCodingChatProject} {
		if slices.Contains(got.Features, word) {
			t.Errorf("a Factory on one computer listed %q: %v", word, got.Features)
		}
	}
}
