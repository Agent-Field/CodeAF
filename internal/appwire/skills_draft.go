package appwire

// FeatureSkillsDraft names an engine that serves skills.draft.estimate and
// skills.draft: a SKILL.md drafted by a model from a chosen chat (or a
// brief), priced before anything is spent. The person saves it with
// skills.create; a blank skill needs no model and is skills.create alone.
const FeatureSkillsDraft = "skills.draft"

// SkillDraftRequest names what the draft is made from: a chat of the
// person's, a brief, or both. Model is optional.
type SkillDraftRequest struct {
	Chat  string `json:"chat,omitempty"`
	Brief string `json:"brief,omitempty"`
	Model string `json:"model,omitempty"`
}

// SkillDraft is an unsaved skill in skills.create's own shape.
type SkillDraft struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Markdown    string `json:"markdown"`
}

type SkillDraftResult struct {
	ServedModel string      `json:"served_model,omitempty"`
	Draft       SkillDraft  `json:"draft"`
	Model       string      `json:"model"`
	Usage       ErrandUsage `json:"usage"`
}

// SkillDrafter prices a skill draft and spends an approved price on it.
type SkillDrafter interface {
	SkillDraftEstimate(SkillDraftRequest) (RoleBuildEstimate, error)
	SkillDraft(RoleBuildApproval) (SkillDraftResult, error)
}

func skillDraftMethod[P, R any](call func(SkillDrafter, P) (R, error)) method {
	return typed(func(e Engine, p P) (*R, error) {
		d, ok := e.(SkillDrafter)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not draft skills with AI")
		}
		out, err := call(d, p)
		return &out, err
	})
}

func init() {
	// skills.draft.estimate {chat?, brief?, model?} answers the role-draft
	// estimate shape (id, model, input_tokens, max_output_tokens,
	// estimated_usd, expires_at). skills.draft {estimate, approve} spends it
	// on one request and answers {draft: {name, description, markdown}}.
	methods["skills.draft.estimate"] = skillDraftMethod(SkillDrafter.SkillDraftEstimate)
	methods["skills.draft"] = skillDraftMethod(SkillDrafter.SkillDraft)
}
