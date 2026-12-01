package api

type OrgSkillSummary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Owner    string `json:"owner"`
	Revision int    `json:"revision"`
	Version  string `json:"version"`
	Source   string `json:"source"`
}

type OrgSkill struct {
	OrgSkillSummary
	Body  string   `json:"skill_md"`
	Files []string `json:"files"`
}

type OrgSkillCatalog struct {
	Skills     []OrgSkillSummary `json:"skills"`
	NextCursor string            `json:"next_cursor,omitempty"`
}
