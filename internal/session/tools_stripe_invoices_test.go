package session

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/connect"
)

func TestStripeInvoicesQueryOnlyReadsWhatItWasAsked(t *testing.T) {
	for _, tc := range []struct {
		limit            int
		status, customer string
		want, bad        string
	}{
		{0, "", "", "limit=10", ""},
		{5, "open", "cus_1", "customer=cus_1&limit=5&status=open", ""},
		{101, "", "", "", "limit"},
		{3, "deleted", "", "", "status"},
		{3, "", "cus_1&limit=100", "", "customer"},
	} {
		got, bad := stripeInvoicesQuery(tc.limit, tc.status, tc.customer)
		if tc.bad != "" {
			if bad == "" {
				t.Errorf("%+v: want refusal", tc)
			}
			continue
		}
		if got != tc.want || bad != "" {
			t.Errorf("%+v: got %q %q", tc, got, bad)
		}
	}
}

func TestStripeListInvoicesIsArmedOnlyByTheProvedRead(t *testing.T) {
	a := &Agent{}
	names := func(s connectStatus) []string {
		var out []string
		for _, tool := range a.familyTools(s) {
			out = append(out, tool.Name)
		}
		return out
	}
	base := connectStatus{ID: "stripe", Name: "Stripe", Connected: true, Auth: connect.AuthKey}
	if got := names(base); len(got) != 1 {
		t.Errorf("unprobed key armed %v", got)
	}
	base.Allowances = map[string]string{connect.AllowanceInvoices: connect.AllowanceRefused}
	if got := names(base); len(got) != 1 {
		t.Errorf("refused read armed %v", got)
	}
	base.Allowances = map[string]string{connect.AllowanceInvoices: connect.AllowanceRead}
	if got := names(base); len(got) != 2 || got[1] != "stripe_list_invoices" {
		t.Errorf("proved read armed %v", got)
	}
	if toolService("stripe_list_invoices") != "stripe" {
		t.Errorf("toolService does not know the invoice read")
	}
}
