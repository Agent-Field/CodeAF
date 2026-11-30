package appwire

import "github.com/Agent-Field/codeaf/internal/skills"

const FeatureSkillsCatalog = "skills.catalog"

type SkillCatalogRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"`
	Plugin      string `json:"plugin,omitempty"`
	Warning     string `json:"warning,omitempty"`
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
