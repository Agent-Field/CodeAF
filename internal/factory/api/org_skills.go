package api

import "github.com/Agent-Field/codeaf/internal/factory"

type OrgSkillSummary struct {
	ID               string                `json:"id"`
	Name             string                `json:"name"`
	Owner            string                `json:"owner"`
	Revision         int                   `json:"revision"`
	Version          string                `json:"version"`
	Source           string                `json:"source"`
	Scope            factory.OrgSkillScope `json:"scope"`
	PermittedTargets []string              `json:"permitted_targets"`
	On               int                   `json:"on"`
	Off              int                   `json:"off"`
	// Description is the one line the skill's own SKILL.md frontmatter gives
	// ("What it does"); absent when it gives none. Hello feature
	// skills.org_catalog_description.
	Description string `json:"description,omitempty"`
	// Uses counts the caller's own chat turns that ran this revision (Used).
	Uses int `json:"uses"`
}

type OrgSkill struct {
	OrgSkillSummary
	Body            string            `json:"skill_md"`
	Files           []string          `json:"files"`
	SupportingFiles map[string]string `json:"supporting_files,omitempty"`
}

type OrgSkillCatalog struct {
	Skills     []OrgSkillSummary `json:"skills"`
	NextCursor string            `json:"next_cursor,omitempty"`
	// Total is how many organization skills the catalog holds across every
	// page, so a count needs no paging. Hello feature skills.org_catalog_total.
	Total int `json:"total"`
}

type OrgSkillUsageRow struct {
	Turn       string `json:"turn"`
	Chat       string `json:"chat"`
	Workstream string `json:"workstream"`
	At         string `json:"at"`
}

type OrgSkillUsage struct {
	Uses       []OrgSkillUsageRow `json:"uses"`
	NextCursor string             `json:"next_cursor,omitempty"`
}
