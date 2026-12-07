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
	// NewChats is whether the person puts this skill in front of every new
	// chat, and Scripts what its scripts may do ("ask" or "disabled"). Hello
	// feature skills.personal_scope.
	NewChats bool   `json:"new_chats,omitempty"`
	Scripts  string `json:"scripts,omitempty"`
	// SkillUses is filled when the engine keeps Personal skill use (hello
	// skills.personal_usage).
	SkillUses
}

// FeatureSkillsPersonalScope names an engine whose skills.catalog rows carry
// new_chats and scripts and that serves skills.personal_scope_set.
const FeatureSkillsPersonalScope = "skills.personal_scope"

// PersonalSkillScoper keeps the person's own rules for a skill.
type PersonalSkillScoper interface {
	SkillScopeSet(name string, newChats bool, scripts string) (SkillCatalogRow, error)
}

type PersonalSkillCatalog interface {
	SkillCatalog() ([]SkillCatalogRow, error)
	SkillCreate(skills.NewSkill) (SkillCatalogRow, error)
}

func init() {
	// skills.personal_scope_set {name, new_chats, scripts}: new_chats puts the
	// skill in front of every new chat from its first message (a chat can
	// still take it off); scripts "disabled" tells agents never to run the
	// skill's scripts, "ask" leaves them under the chat's approval posture.
	methods["skills.personal_scope_set"] = typed(func(e Engine, p struct {
		Name     string `json:"name"`
		NewChats bool   `json:"new_chats"`
		Scripts  string `json:"scripts"`
	}) (*SkillCatalogRow, error) {
		if p.Name == "" || len(p.Name) > 128 || (p.Scripts != "" && p.Scripts != "ask" && p.Scripts != "disabled") {
			return nil, Errorf(CodeBadParams, "choose a skill and scripts ask or disabled")
		}
		sc, ok := e.(PersonalSkillScoper)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot keep skill defaults")
		}
		row, err := sc.SkillScopeSet(p.Name, p.NewChats, p.Scripts)
		return &row, err
	})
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
	More bool         `json:"more,omitempty"`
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

// PersonalSkillRead reads one Personal skill whole for skills.read. Its
// method is not named SkillRead because PersonalSkillReader (skills.personal_read)
// already takes that name with another answer.
type PersonalSkillRead interface {
	SkillReadWhole(name string) (SkillRead, error)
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
		row, err := reader.SkillReadWhole(p.Name)
		return &row, err
	})
}
