package serve

import (
	"encoding/json"
	"testing"
)

func TestOrganizationMembersCanShareAndReadSavedRoles(t *testing.T) {
	o := newWSOrg(t)
	var shared struct{ ID, By string }
	o.do(t, "santosh", "POST", "/v1/library/roles", -1, json.RawMessage(`{"name":"Proofreader","instructions":"Check spelling.","effort":"medium","budget_usd":1.5}`), 201, &shared)
	if shared.ID == "" || shared.By != "santosh" {
		t.Fatalf("shared role: %+v", shared)
	}
	var list struct {
		Roles []struct {
			ID, By, Instructions, Effort string
			BudgetUSD                    float64 `json:"budget_usd"`
		}
	}
	o.do(t, "mia", "GET", "/v1/library/roles", -1, nil, 200, &list)
	if len(list.Roles) != 1 || list.Roles[0].ID != shared.ID || list.Roles[0].Instructions != "Check spelling." || list.Roles[0].Effort != "medium" || list.Roles[0].BudgetUSD != 1.5 {
		t.Fatalf("organization catalog: %+v", list)
	}
	o.do(t, "mia", "POST", "/v1/library/roles", -1, json.RawMessage(`{"name":"Unsafe","instructions":"Check spelling.","budget_usd":-1}`), 422, nil)
}
