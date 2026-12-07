package session

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/connect"
	"github.com/Agent-Field/codeaf/internal/exec/bare"
)

// allowanceFamily is each tool a key's proved read arms, by the service it
// belongs to, so the capability gate judges it as that service's read.
var allowanceFamily = map[string]string{
	connect.AllowanceTool("stripe", connect.AllowanceInvoices): "stripe",
}

const (
	stripeInvoicesDefault = 10
	stripeInvoicesMax     = 100
)

var stripeInvoiceStatuses = map[string]bool{"draft": true, "open": true, "paid": true, "uncollectible": true, "void": true}

const stripeListInvoicesSchemaJSON = `{"type":"object","properties":{"limit":{"type":"integer","minimum":1,"maximum":100,"description":"How many invoices, newest first (default 10)"},"status":{"type":"string","enum":["draft","open","paid","uncollectible","void"],"description":"Only invoices in this state (optional)"},"customer":{"type":"string","description":"Only this customer's invoices, a Stripe id such as cus_123 (optional)"}},"additionalProperties":false}`

// stripeInvoicesQuery is the one query the tool may send. It only ever reads.
func stripeInvoicesQuery(limit int, status, customer string) (string, string) {
	if limit == 0 {
		limit = stripeInvoicesDefault
	}
	if limit < 1 || limit > stripeInvoicesMax {
		return "", "Invalid arguments: limit is 1 to 100"
	}
	values := url.Values{"limit": {strconv.Itoa(limit)}}
	if status = strings.TrimSpace(status); status != "" {
		if !stripeInvoiceStatuses[status] {
			return "", "Invalid arguments: status is draft, open, paid, uncollectible or void"
		}
		values.Set("status", status)
	}
	if customer = strings.TrimSpace(customer); customer != "" {
		if !strings.HasPrefix(customer, "cus_") || strings.ContainsAny(customer, "&=?/# ") {
			return "", "Invalid arguments: customer is a Stripe customer id such as cus_123"
		}
		values.Set("customer", customer)
	}
	return values.Encode(), ""
}

// stripeListInvoicesTool lists a connected Stripe account's invoices. It is
// armed only when the key proved the invoice read at connect time, and it is
// a GET with a fixed path: nothing it does can write.
func (a *Agent) stripeListInvoicesTool(service connectStatus) bare.Tool {
	id, name := service.ID, service.Name
	return bare.Tool{
		Name:        connect.AllowanceTool("stripe", connect.AllowanceInvoices),
		Description: "List invoices on the person's connected " + name + " account, newest first. Read-only: it never creates, pays, voids or sends anything.",
		Schema:      json.RawMessage(stripeListInvoicesSchemaJSON),
		Execute: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
			var parsed struct {
				Limit    int    `json:"limit"`
				Status   string `json:"status"`
				Customer string `json:"customer"`
			}
			if err := decodeToolArguments(args, &parsed); err != nil {
				return rejectToolArguments(ctx, "Invalid arguments: "+err.Error()), true, nil
			}
			query, bad := stripeInvoicesQuery(parsed.Limit, parsed.Status, parsed.Customer)
			if bad != "" {
				return rejectToolArguments(ctx, bad), true, nil
			}
			if failed := a.serviceStanding(ctx, id, name); failed != "" {
				return failed, true, nil
			}
			text, err := a.connect.Request(ctx, id, "GET", "/v1/invoices", query, "")
			if err != nil {
				return "That call to " + name + " failed: " + err.Error(), true, nil
			}
			return text, false, nil
		},
	}
}
