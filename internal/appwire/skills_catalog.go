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

// FeatureSkillsPersonalRead names an engine that serves skills.personal_read.
const FeatureSkillsPersonalRead = "skills.personal_read"

// PersonalSkill is one Personal skill's own SKILL.md and the names of the
// files beside it. More says the file list was cut at its bound.
type PersonalSkill struct {
	Name    string   `json:"name"`
	Source  string   `json:"source"`
	SkillMD string   `json:"skill_md"`
	Files   []string `json:"files"`
	// FileSizes is each listed file's size in bytes, keyed by its name in
	// files. Hello skills.personal_file_sizes.
	FileSizes map[string]int64 `json:"file_sizes,omitempty"`
	// Uses is how many turns carried this skill on this computer and the
	// most recent ones; absent when none has. Hello skills.uses.
	Uses *skills.Uses `json:"uses,omitempty"`
	More      bool             `json:"more,omitempty"`
}

// PersonalSkillReader reads one skill from the person's own catalog.
type PersonalSkillReader interface {
	SkillRead(name string) (PersonalSkill, error)
}

func init() {
	methods["skills.personal_read"] = typed(func(e Engine, p struct {
		Name string `json:"name"`
	}) (*PersonalSkill, error) {
		if p.Name == "" || len(p.Name) > 128 {
			return nil, Errorf(CodeBadParams, "skills.personal_read needs a skill name")
		}
		reader, ok := e.(PersonalSkillReader)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot read a Personal skill")
		}
		out, err := reader.SkillRead(p.Name)
		if err != nil {
			return nil, err
		}
		out.Files = nonNil(out.Files)
		return &out, nil
	})
}
