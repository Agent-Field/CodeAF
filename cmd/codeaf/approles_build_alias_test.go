package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
)

// A floating id ("~vendor/model-latest") lists no endpoints of its own at the
// router, so pricing it by its own id found none and Afi's brain refused every
// call with "the configured model has no available price" (owner, 2026-12-04:
// "ok thanks" in a thread). It is priced by its alias target's endpoints.
func TestRoleDraftRatesPricesAFloatingIDByItsAliasTarget(t *testing.T) {
	t.Setenv("CODEAF_HOME", t.TempDir())
	const models = `{"data":[
	 {"id":"~acme/flash-latest","canonical_slug":"~acme/flash-latest","alias_target":{"slug":"acme/flash-0731"},"context_length":8192,"pricing":{"prompt":"0.00000005","completion":"0.0000003"}},
	 {"id":"acme/flash-0731","canonical_slug":"acme/flash-0731","context_length":8192,"pricing":{"prompt":"0.00000005","completion":"0.0000003"}}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/models/acme/flash-0731/endpoints"):
			_, _ = w.Write([]byte(`{"data":{"endpoints":[{"pricing":{"prompt":"0.00000006","completion":"0.0000004"}}]}}`))
		case strings.HasSuffix(r.URL.Path, "/endpoints"):
			_, _ = w.Write([]byte(`{"data":{"endpoints":[]}}`))
		case strings.HasSuffix(r.URL.Path, "/models"):
			_, _ = w.Write([]byte(models))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cat := catalog.Load(t.Context(), catalog.Options{BaseURL: srv.URL, Dir: t.TempDir(), NoDedicatedMedia: true})
	if row, ok := cat.Model("~acme/flash-latest"); !ok || row.AliasTarget != "acme/flash-0731" {
		t.Fatalf("catalog row: %+v %v", row, ok)
	}
	settings := config.Config{Models: cat}
	cc := settings.ClientConfig("~acme/flash-latest")
	cc.BaseURL, cc.APIKey, cc.Direct = srv.URL, "test-key", false
	rates, known := roleDraftRates(settings, cc)
	if !known {
		t.Fatal("a floating id with a priced alias target must be known")
	}
	if rates.Output < 0.0000004 {
		t.Fatalf("priced by the target's endpoints: %+v", rates)
	}
}
