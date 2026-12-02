package appwire

import "encoding/json"

// FeatureRolesSpend: roles.spend answers what the chats a role started have
// spent this month.
const FeatureRolesSpend = "roles.spend"

// RoleSpend is roles.spend: this calendar month (local days from..to) of the
// chats roles.start made from the role on this computer. CostUSD is absent
// when no line carried a price. BudgetUSD is the role's per-chat cap, if
// set; whether a chat hit it is not recorded.
type RoleSpend struct {
	Role            string   `json:"role"`
	From            string   `json:"from"`
	To              string   `json:"to"`
	Chats           int      `json:"chats"`
	Calls           int      `json:"calls"`
	TokensIn        int64    `json:"tokens_in"`
	TokensOut       int64    `json:"tokens_out"`
	CostUSD         *float64 `json:"cost_usd,omitempty"`
	UnpricedRecords int      `json:"unpriced_records,omitempty"`
	BudgetUSD       *float64 `json:"budget_usd,omitempty"`
}

// RoleSpender serves roles.spend.
type RoleSpender interface {
	RoleSpend(id string) (RoleSpend, error)
}

func init() {
	methods["roles.spend"] = shaped[crewID, RoleSpend](func(e Engine, raw json.RawMessage) (*RoleSpend, error) {
		r, ok := e.(RoleSpender)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve roles.spend")
		}
		var p crewID
		if err := decodeStrict("roles.spend", raw, &p); err != nil {
			return nil, err
		}
		if err := needID("roles.spend", p.ID); err != nil {
			return nil, err
		}
		out, err := r.RoleSpend(p.ID)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
