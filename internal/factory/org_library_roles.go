package factory

import "time"

// OrgLibraryRoleSpec is the portable part of a saved role. Folder paths,
// member assignments and local profile data stay on the owner's device.
type OrgLibraryRoleSpec struct {
	Name         string   `json:"name"`
	Instructions string   `json:"instructions"`
	Model        string   `json:"model,omitempty"`
	Effort       string   `json:"effort,omitempty"`
	Posture      string   `json:"posture,omitempty"`
	BudgetUSD    *float64 `json:"budget_usd,omitempty"`
}

type OrgLibraryRole struct {
	OrgLibraryRoleSpec
	ID     string    `json:"id"`
	By     string    `json:"by"`
	MadeAt time.Time `json:"made_at"`
}
