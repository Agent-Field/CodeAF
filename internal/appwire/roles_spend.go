package appwire

// FeatureRolesSpend names roles.spend.
const FeatureRolesSpend = "roles.spend"

// RoleSpendParams asks for one saved role's spend over local days From..To
// (YYYY-MM-DD, as spend.ledger reads them).
type RoleSpendParams struct {
	ID   string `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`
}

// RoleSpend is the ledger added up over the chats a role started
// (roles.start, from the build that records them) and its crew copies:
// how many of those chats spent anything in the range, and their records,
// calls, tokens and priced cost. CostUSD is absent when no record was priced.
type RoleSpend struct {
	ID              string   `json:"id"`
	From            string   `json:"from"`
	To              string   `json:"to"`
	Chats           int      `json:"chats"`
	ChatsStarted    int      `json:"chats_started"`
	Records         int      `json:"records"`
	Calls           int      `json:"calls"`
	TokensIn        int64    `json:"tokens_in"`
	TokensOut       int64    `json:"tokens_out"`
	CostUSD         *float64 `json:"cost_usd,omitempty"`
	UnpricedRecords int      `json:"unpriced_records,omitempty"`
	// BudgetUSD is the role's per-chat cap, if set; whether a chat hit it is
	// not recorded.
	BudgetUSD *float64 `json:"budget_usd,omitempty"`
}

// RoleSpender is the engine's half of roles.spend.
type RoleSpender interface {
	RoleSpend(RoleSpendParams) (RoleSpend, error)
}

func init() {
	methods["roles.spend"] = typed(func(e Engine, p RoleSpendParams) (*RoleSpend, error) {
		s, ok := e.(RoleSpender)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve roles.spend")
		}
		if !plainText(p.ID, 128) {
			return nil, Errorf(CodeBadParams, "name the role by id")
		}
		out, err := s.RoleSpend(p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
