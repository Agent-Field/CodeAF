package clientrun

import (
	"encoding/json"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

type phoneRoleReader interface {
	Roles() ([]appwire.Role, error)
}

type phoneSkillReader interface {
	SkillCatalog() ([]appwire.SkillCatalogRow, error)
}

type phoneRole struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Model        string `json:"model,omitempty"`
	Instructions string `json:"instructions,omitempty"`
}

type phoneSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Plugin      string `json:"plugin,omitempty"`
}

func (r *Runner) phoneDirectory(method string, raw json.RawMessage) (any, string) {
	var p struct {
		ID    string `json:"id"`
		After string `json:"after"`
		Limit int    `json:"limit"`
	}
	if strictJSON(raw, &p) != nil || len(p.ID) > 256 || len(p.After) > 256 ||
		p.Limit < 0 || p.Limit > 20 || p.ID != "" && (p.After != "" || p.Limit != 0) {
		return nil, "bad_call"
	}
	if p.Limit == 0 {
		p.Limit = 12
	}
	if method == "phone.roles" {
		reader, ok := r.cfg.Engine.(phoneRoleReader)
		if !ok {
			return nil, "unavailable"
		}
		roles, err := reader.Roles()
		if err != nil {
			return nil, "failed"
		}
		rows := make([]phoneRole, 0, len(roles))
		for _, role := range roles {
			if p.ID != "" && p.ID != role.ID {
				continue
			}
			row := phoneRole{ID: role.ID, Name: phonefeed.DisplayText(role.Name, 240), Model: role.Model}
			if p.ID != "" {
				row.Instructions = phonefeed.DisplayText(role.Instructions, 3000)
				return map[string]any{"v": 1, "role": row}, ""
			}
			rows = append(rows, row)
		}
		if p.ID != "" {
			return nil, "not_found"
		}
		return pageWork(rows, func(row phoneRole) string { return row.ID }, func(phoneRole) string { return "" }, p.After, p.Limit), ""
	}
	reader, ok := r.cfg.Engine.(phoneSkillReader)
	if !ok {
		return nil, "unavailable"
	}
	skills, err := reader.SkillCatalog()
	if err != nil {
		return nil, "failed"
	}
	rows := make([]phoneSkill, 0, len(skills))
	for _, skill := range skills {
		if p.ID != "" && p.ID != skill.Name {
			continue
		}
		row := phoneSkill{ID: skill.Name, Name: skill.Name, Description: phonefeed.DisplayText(skill.Description, 360), Plugin: skill.Plugin}
		if p.ID != "" {
			row.Description = phonefeed.DisplayText(skill.Description, 3000)
			return map[string]any{"v": 1, "skill": row}, ""
		}
		rows = append(rows, row)
	}
	if p.ID != "" {
		return nil, "not_found"
	}
	return pageWork(rows, func(row phoneSkill) string { return row.ID }, func(phoneSkill) string { return "" }, p.After, p.Limit), ""
}
