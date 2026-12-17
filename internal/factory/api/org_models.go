package api

// FeatureOrgModels advertises GET /v1/org/models ([OrgModels]).
const FeatureOrgModels = "org_models"

// OrgModels is GET /v1/org/models: the text models the organization's model
// provider offers, so an operator can choose the organization's model without
// holding a local provider key.
type OrgModels struct {
	Provider string     `json:"provider"`
	Models   []OrgModel `json:"models"`
}

// OrgModel is one text model offered by the organization's provider. Unknown
// numbers are omitted rather than sent as zero.
type OrgModel struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name,omitempty"`
	ContextLength        int      `json:"context_length,omitempty"`
	PromptUSDPerMTok     *float64 `json:"prompt_usd_per_mtok,omitempty"`
	CompletionUSDPerMTok *float64 `json:"completion_usd_per_mtok,omitempty"`
}
