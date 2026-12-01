package api

const (
	ProjectMergeInherit    = "inherit"
	ProjectMergeManualOnly = "manual_only"
)

// ProjectFactoryPolicyPut changes only the project's merge restriction.
type ProjectFactoryPolicyPut struct {
	MergePolicy string `json:"merge_policy"`
}

// ProjectFactoryPolicy returns the available restrictions. Inherit applies the
// existing Factory pipeline and repository policy.
type ProjectFactoryPolicy struct {
	Rev                  int      `json:"rev"`
	MergePolicy          string   `json:"merge_policy"`
	AllowedMergePolicies []string `json:"allowed_merge_policies"`
}
