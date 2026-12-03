package appwire

import (
	"net/http"
	"net/url"
	"regexp"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── factory.org_spend_ledger: the organization's month by person and job ───
//
//	factory.org_spend_ledger {connection, month?} -> OrgSpendLedger
//	  GET /v1/org/spend/ledger?month=YYYY-MM
//
// The operator and the organization's administrators read every person's
// rows; anyone else reads only their own (everyone: false). A row from a
// person's own space names neither its project nor its chat.

// FeatureOrgSpendLedger is the hello word for factory.org_spend_ledger.
const FeatureOrgSpendLedger = "org_spend_ledger"

type orgSpendLedgerParams struct {
	OrgConn
	Month string `json:"month,omitempty"`
}

var spendLedgerMonth = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

func init() {
	const name = "factory.org_spend_ledger"
	methods[name] = orgMethod[orgSpendLedgerParams, api.OrgSpendLedger](name, func(p orgSpendLedgerParams) (OrgRequest, error) {
		path := "/v1/org/spend/ledger"
		if p.Month != "" {
			if !spendLedgerMonth.MatchString(p.Month) {
				return OrgRequest{}, Errorf(CodeBadParams, "month must be YYYY-MM")
			}
			path += "?month=" + url.QueryEscape(p.Month)
		}
		return OrgRequest{Method: http.MethodGet, Path: path}, nil
	})
}
