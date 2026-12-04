package catalog

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// A floating id lists no endpoints of its own, so a quote on it had no ceiling
// and every provider call on it was refused (owner, 2026-12-04: Afi's thread
// replies on "~deepseek/deepseek-v4-flash-latest"). It is priced by the model
// its alias points at, and the model list is read once for it.
func TestTextEndpointRatesPricesAFloatingIDByItsAliasTarget(t *testing.T) {
	var lists atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/models/acme/flash-0731/endpoints"):
			_, _ = w.Write([]byte(`{"data":{"endpoints":[{"pricing":{"prompt":"0.00000006","completion":"0.0000004"}}]}}`))
		case strings.HasSuffix(r.URL.Path, "/endpoints"):
			_, _ = w.Write([]byte(`{"data":{"endpoints":[]}}`))
		case strings.HasSuffix(r.URL.Path, "/models"):
			lists.Add(1)
			_, _ = w.Write([]byte(`{"data":[
			 {"id":"~acme/flash-latest","alias_target":{"slug":"acme/flash-0731"},"pricing":{"prompt":"0.00000005","completion":"0.0000003"}},
			 {"id":"~acme/loop-latest","alias_target":{"slug":"~acme/loop-latest"},"pricing":{"prompt":"0.00000005","completion":"0.0000003"}},
			 {"id":"acme/flash-0731","pricing":{"prompt":"0.00000005","completion":"0.0000003"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	opts := Options{BaseURL: srv.URL}
	for range 2 {
		rates, err := TextEndpointRates(t.Context(), opts, "~acme/flash-latest")
		if err != nil {
			t.Fatalf("a floating id with a listed target: %v", err)
		}
		if rates.Output != 0.0000004 {
			t.Fatalf("priced by the target's endpoints: %+v", rates)
		}
	}
	if n := lists.Load(); n != 1 {
		t.Fatalf("model list read %d times, want once", n)
	}
	if _, err := TextEndpointRates(t.Context(), opts, "~acme/loop-latest"); err == nil {
		t.Fatal("a target that floats again is not followed")
	}
	if _, err := TextEndpointRates(t.Context(), opts, "acme/none"); err == nil {
		t.Fatal("a plain id with no endpoints still has no rates")
	}
}
