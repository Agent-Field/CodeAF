package api

import "errors"

const (
	ProjectMergeInherit    = "inherit"
	ProjectMergeManualOnly = "manual_only"
)

// ProjectFactoryPolicyPut changes the named project policy fields.
type ProjectFactoryPolicyPut struct {
	MergePolicy     string    `json:"merge_policy,omitempty"`
	ProofRecipients *[]string `json:"proof_recipients,omitempty"`
}

func (p ProjectFactoryPolicyPut) Validate() error {
	switch p.MergePolicy {
	case "":
		if p.ProofRecipients == nil {
			return errors.New("name a merge policy or proof recipients to change")
		}
	case ProjectMergeInherit, ProjectMergeManualOnly:
	default:
		return errors.New("merge_policy must be inherit or manual_only")
	}
	return nil
}

// ProjectFactoryPolicy returns the available restrictions. Inherit applies the
// existing Factory pipeline and repository policy.
type ProjectFactoryPolicy struct {
	Rev                  int      `json:"rev"`
	MergePolicy          string   `json:"merge_policy"`
	AllowedMergePolicies []string `json:"allowed_merge_policies"`
	ProofRecipients      []string `json:"proof_recipients"`
}

// ProjectFactoryProofs delivers proofs to a selected recipient in a project.
type ProjectFactoryProofs struct {
	Proofs []ProjectFactoryProof `json:"proofs"`
}

type ProjectFactoryProof struct {
	Job    int     `json:"job"`
	Title  string  `json:"title"`
	Claims []Claim `json:"claims"`
}
