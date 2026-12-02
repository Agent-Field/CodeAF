package appwire

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/skills"
)

const FeatureSkillsCatalog = "skills.catalog"

type SkillCatalogRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"`
	Plugin      string `json:"plugin,omitempty"`
	Warning     string `json:"warning,omitempty"`
	// SkillUses is filled when the engine keeps Personal skill use (hello
	// skills.personal_usage).
	SkillUses
}

type PersonalSkillCatalog interface {
	SkillCatalog() ([]SkillCatalogRow, error)
	SkillCreate(skills.NewSkill) (SkillCatalogRow, error)
}

func init() {
	methods["skills.catalog"] = typed(func(e Engine, _ struct{}) (*[]SkillCatalogRow, error) {
		catalog, ok := e.(PersonalSkillCatalog)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine has no Personal skill catalog")
		}
		rows, err := catalog.SkillCatalog()
		rows = nonNil(rows)
		return &rows, err
	})
	methods["skills.create"] = typed(func(e Engine, p skills.NewSkill) (*SkillCatalogRow, error) {
		catalog, ok := e.(PersonalSkillCatalog)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot create a Personal skill")
		}
		row, err := catalog.SkillCreate(p)
		return &row, err
	})
}

// FeatureSkillsUsage advertises uses on skills.catalog rows and skills.read.
const FeatureSkillsUsage = "skills.personal_usage"

// SkillUses is how often a Personal skill ran: chat turns in all, this
// calendar month, and the newest.
type SkillUses struct {
	Uses      int        `json:"uses"`
	UsesMonth int        `json:"uses_month"`
	LastUsed  *time.Time `json:"last_used,omitempty"`
}

// SkillFile is one file in a skill's folder, by path under it.
type SkillFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// SkillRecentUse is one turn that carried the skill.
type SkillRecentUse struct {
	At   time.Time `json:"at"`
	Chat string    `json:"chat,omitempty"`
}

// SkillRead is one Personal skill whole (L09): its SKILL.md, its files with
// sizes, the frontmatter version when it has one, and its uses.
type SkillRead struct {
	SkillCatalogRow
	Body    string           `json:"skill_md"`
	Version string           `json:"version,omitempty"`
	Files   []SkillFile      `json:"files"`
	Recent  []SkillRecentUse `json:"recent"`
}

type skillReadParams struct {
	Name string `json:"name"`
}

// PersonalSkillRead reads one Personal skill.
type PersonalSkillRead interface {
	SkillRead(name string) (SkillRead, error)
}

func init() {
	methods["skills.read"] = typed(func(e Engine, p skillReadParams) (*SkillRead, error) {
		reader, ok := e.(PersonalSkillRead)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot read a Personal skill")
		}
		if p.Name == "" || len(p.Name) > 200 {
			return nil, Errorf(CodeBadParams, "name is the skill's name")
		}
		row, err := reader.SkillRead(p.Name)
		return &row, err
	})
}
