package api

import "time"

type OrgOrganizeScope struct {
	Source  string   `json:"source"`
	Chat    string   `json:"chat"`
	Project string   `json:"project"`
	Files   []string `json:"files,omitempty"`
}

type OrgOrganizeItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision int    `json:"revision"`
	Action   string `json:"action"`
}

type OrgOrganizePlan struct {
	Approval       string            `json:"approval"`
	ExpiresAt      time.Time         `json:"expires_at"`
	USD            float64           `json:"usd"`
	Scope          OrgOrganizeScope  `json:"scope"`
	Revision       int               `json:"revision"`
	SourceRevision int               `json:"source_revision"`
	Items          []OrgOrganizeItem `json:"items"`
}

type OrgOrganizeReceipt struct {
	ID       string `json:"id"`
	Link     string `json:"link"`
	Revision int    `json:"revision"`
}

type OrgOrganizeApplied struct {
	Project  string               `json:"project"`
	Receipts []OrgOrganizeReceipt `json:"receipts"`
}
