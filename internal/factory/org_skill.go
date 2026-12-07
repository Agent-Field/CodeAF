package factory

type OrgSkillScope struct {
	Revision int      `json:"revision"`
	NewChats bool     `json:"new_chats"`
	Roles    []string `json:"roles"`
	Scripts  string   `json:"scripts"`
}

// OrgSkillUse records the skill revisions supplied on one completed chat turn.
type OrgSkillUse struct {
	Turn       string         `json:"turn"`
	Chat       string         `json:"chat"`
	Workstream string         `json:"workstream"`
	At         string         `json:"at"`
	Skills     map[string]int `json:"skills"`
}
