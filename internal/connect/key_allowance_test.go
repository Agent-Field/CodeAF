package connect

import (
	"context"
	"net/http"
	"slices"
	"testing"
)

// withProbe gives the test service one named read for the test's length.
func withProbe(t *testing.T, name, path string) {
	t.Helper()
	previous, had := allowanceProbes["example"]
	allowanceProbes["example"] = []allowanceProbe{{name, path}}
	t.Cleanup(func() {
		if had {
			allowanceProbes["example"] = previous
		} else {
			delete(allowanceProbes, "example")
		}
	})
}

// A key whose probe answers is recorded as able to read; one refused is not,
// and the refusal does not stop the connection.
func TestConnectKeyProvesEachNamedRead(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
	}{{http.StatusOK, AllowanceRead}, {http.StatusForbidden, AllowanceRefused}} {
		withProbe(t, "invoices", "/v1/invoices?limit=1")
		manager, _, _ := keyManager(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/invoices" {
				w.WriteHeader(tc.status)
			}
			_, _ = w.Write([]byte(`{}`))
		}), nil)
		status, err := manager.ConnectKey(context.Background(), "example", "sk-restricted")
		if err != nil {
			t.Fatalf("ConnectKey: %v", err)
		}
		if got := status.Allowances["invoices"]; got != tc.want {
			t.Errorf("status %d: allowance = %q, want %q", tc.status, got, tc.want)
		}
		if manager.Allows("example", "invoices") != (tc.want == AllowanceRead) {
			t.Errorf("status %d: Allows disagrees with the record", tc.status)
		}
		services := manager.Services()
		if services[0].Allowances["invoices"] != tc.want {
			t.Errorf("Services() lost the allowance: %+v", services[0].Allowances)
		}
	}
}

// Only proved reads are listed for the desk.
func TestAllowanceNamesListsOnlyReads(t *testing.T) {
	got := allowanceNames(map[string]string{"b": AllowanceRead, "c": AllowanceRefused, "a": AllowanceRead})
	if !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("allowanceNames = %v", got)
	}
}

// The invoice read is a read capability, not an act.
func TestStripeListInvoicesIsARead(t *testing.T) {
	if AllowanceTool("stripe", AllowanceInvoices) != "stripe_list_invoices" {
		t.Fatalf("stripe invoices arms no tool")
	}
	if !slices.Contains(allowanceTools("stripe"), "stripe_list_invoices") {
		t.Errorf("allowanceTools(stripe) = %v", allowanceTools("stripe"))
	}
}
