package connect

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
)

// ── WHAT A KEY MAY READ, PROVED ONCE AT CONNECT ─────────────────────────────
//
// A key is not one permission. A restricted Stripe key can be good for
// customers and refused on invoices, and a connected key alone does not say
// which. So a service that has a named read worth offering on its own carries
// a probe for it: one cheap GET, made with the key when it is connected, whose
// answer is written beside the connection as an allowance. Nothing is guessed:
// a probe that did not answer 2xx is refused, and a service with no probe has
// no allowances at all.

// Allowance values.
const (
	AllowanceRead    = "read"
	AllowanceRefused = "refused"
)

// AllowanceInvoices is a Stripe key's invoice read.
const AllowanceInvoices = "invoices"

type allowanceProbe struct{ name, path string }

// allowanceProbes are the named reads proved per service, by service id.
var allowanceProbes = map[string][]allowanceProbe{
	"stripe": {{AllowanceInvoices, "/v1/invoices?limit=1"}},
}

// AllowanceTool is the read-only tool an allowance arms, by service and
// allowance: it is named here so the capability registry (catalog.go) and
// the belt (internal/session) agree on it.
func AllowanceTool(service, allowance string) string {
	if service == "stripe" && allowance == AllowanceInvoices {
		return "stripe_list_invoices"
	}
	return ""
}

// allowanceTools are every tool an allowance can arm for service.
func allowanceTools(service string) []string {
	var out []string
	for _, p := range allowanceProbes[service] {
		if tool := AllowanceTool(service, p.name); tool != "" {
			out = append(out, tool)
		}
	}
	return out
}

// probeAllowances runs service's probes against address with client.
func probeAllowances(ctx context.Context, client *http.Client, service, address string) map[string]string {
	probes := allowanceProbes[service]
	if len(probes) == 0 {
		return nil
	}
	out := make(map[string]string, len(probes))
	for _, p := range probes {
		out[p.name] = AllowanceRefused
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(address, "/")+p.path, nil)
		if err != nil {
			continue
		}
		response, err := client.Do(request)
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxResponseBytes))
		_ = response.Body.Close()
		if response.StatusCode >= 200 && response.StatusCode < 300 {
			out[p.name] = AllowanceRead
		}
	}
	return out
}

// Allows reports whether a connected key's probe proved this allowance.
func (m *Manager) Allows(service, allowance string) bool {
	entries, err := m.store.load()
	if err != nil {
		return false
	}
	record, ok := entries[service]
	return ok && record.usable() && record.Allowances[allowance] == AllowanceRead
}

// allowanceNames is a stable list of an allowance map's proved reads.
func allowanceNames(allowances map[string]string) []string {
	var out []string
	for name, state := range allowances {
		if state == AllowanceRead {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}
