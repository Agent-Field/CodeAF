package appwire

import "time"

// RoleBuildRequest asks for a price before sending a role brief to a model.
type RoleBuildRequest struct {
	Brief string `json:"brief"`
	Model string `json:"model,omitempty"`
	// Chat drafts the role from that chat's conversation (hello
	// roles.build_from_chat): the person's and the agent's words, newest kept
	// when long, go to the model with the brief, which may then be empty. The
	// estimate prices the whole prompt, chat included.
	Chat string `json:"chat,omitempty"`
}

// FeatureRoleBuildFromChat advertises roles.build.estimate's chat param.
const FeatureRoleBuildFromChat = "roles.build_from_chat"

type RoleBuildEstimate struct {
	ID              string     `json:"id,omitempty"`
	Model           string     `json:"model"`
	Provider        string     `json:"provider,omitempty"`
	InputTokens     int        `json:"input_tokens"`
	MaxOutputTokens int        `json:"max_output_tokens"`
	EstimatedUSD    *float64   `json:"estimated_usd,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
}

type RoleBuildApproval struct {
	Estimate string `json:"estimate"`
	Approve  bool   `json:"approve"`
}

type RoleBuildDraft struct {
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
}

type RoleBuildResult struct {
	ServedModel string         `json:"served_model,omitempty"`
	Draft       RoleBuildDraft `json:"draft"`
	Model       string         `json:"model"`
	Usage       ErrandUsage    `json:"usage"`
}

type RoleBuilder interface {
	RoleBuildEstimate(RoleBuildRequest) (RoleBuildEstimate, error)
	RoleBuild(RoleBuildApproval) (RoleBuildResult, error)
}

const FeatureRoleBuild = "roles.build"

func roleBuildMethod[P, R any](call func(RoleBuilder, P) (R, error)) method {
	return typed(func(e Engine, p P) (*R, error) {
		builder, ok := e.(RoleBuilder)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not draft roles with AI")
		}
		result, err := call(builder, p)
		return &result, err
	})
}

func init() {
	methods["roles.build.estimate"] = roleBuildMethod(RoleBuilder.RoleBuildEstimate)
	methods["roles.build"] = roleBuildMethod(RoleBuilder.RoleBuild)
}
