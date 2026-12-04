package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/catalog"
	"github.com/Agent-Field/codeaf/internal/config"
)

// A floating id is served, and answered, as its alias target, so Afi's brain
// refused every reply on one: "the reply did not come from the quoted model"
// (owner, 2026-12-04). The target, by id or by its dated slug, is the quoted
// model; any other model still is not.
func TestAfiQuotedModelTakesAFloatingIDsTarget(t *testing.T) {
	t.Setenv("CODEAF_HOME", t.TempDir())
	const models = `{"data":[
	 {"id":"~acme/flash-latest","canonical_slug":"~acme/flash-latest","alias_target":{"slug":"acme/flash-0731"},"context_length":8192,"pricing":{"prompt":"0.00000005","completion":"0.0000003"}},
	 {"id":"acme/flash-0731","canonical_slug":"acme/flash-20260731","context_length":8192,"pricing":{"prompt":"0.00000005","completion":"0.0000003"}},
	 {"id":"acme/other","canonical_slug":"acme/other-20260101","context_length":8192,"pricing":{"prompt":"0.00000005","completion":"0.0000003"}}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(models))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	settings := config.Config{Models: catalog.Load(t.Context(), catalog.Options{BaseURL: srv.URL, Dir: t.TempDir(), NoDedicatedMedia: true})}
	for _, c := range []struct {
		quoted, got string
		want        bool
	}{
		{"acme/flash-0731", "acme/flash-0731", true},
		{"~acme/flash-latest", "~acme/flash-latest", true},
		{"~acme/flash-latest", "acme/flash-0731", true},
		{"~acme/flash-latest", "acme/flash-20260731", true},
		{"~acme/flash-latest", "acme/other", false},
		{"acme/flash-0731", "acme/other", false},
	} {
		if got := afiQuotedModel(settings, c.quoted, c.got); got != c.want {
			t.Errorf("afiQuotedModel(%q, %q) = %v, want %v", c.quoted, c.got, got, c.want)
		}
	}
	if afiQuotedModel(config.Config{}, "~acme/flash-latest", "acme/flash-0731") {
		t.Error("with no catalog, only the quoted id itself")
	}
}
