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
	if slices.Contains(got.Features, api.FeatureOrgCanvasCommand) {
		t.Errorf("a server without canvas-core listed %q", api.FeatureOrgCanvasCommand)
	}
	org.h.config.Canvas = canvasrpc.New("canvas", org.st.CanvasRoot())
	org.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	if !slices.Contains(got.Features, api.FeatureOrgCanvasCommand) {
		t.Errorf("a server with canvas-core did not list %q: %v", api.FeatureOrgCanvasCommand, got.Features)
	}

	solo := peopleV2Setup(t, api.FactorySolo)
	got = api.Features{}
	solo.request(t, http.MethodGet, "/v1/features", "operator-secret", nil, 200, &got)
	for _, word := range []string{api.FeatureOrgActivity, api.FeatureOrgProfileAppearance, api.FeatureOrgCanvasCommand} {
		if slices.Contains(got.Features, word) {
			t.Errorf("a Factory on one computer listed %q: %v", word, got.Features)
		}
	}
}
