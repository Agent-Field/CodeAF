package skills

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

var ErrInvalidNewSkill = errors.New("invalid skill")

// NewSkill is a person's own procedure. Markdown is the body below generated
// frontmatter, so the folder name and discovery identity always agree.
type NewSkill struct {
	Name        string `json:"name" yaml:"name"`
	Description string `json:"description" yaml:"description"`
	Markdown    string `json:"markdown" yaml:"-"`
}

// Create publishes a SKILL.md on the Personal shelf. It does not run or attach
// the skill. A name is reserved exclusively before any content is written.
func Create(ownHome string, ask NewSkill) (Skill, error) {
	ask.Name = strings.TrimSpace(ask.Name)
	ask.Description = oneLine(strings.TrimSpace(ask.Description))
	if len(ask.Name) > maxNameRunes || !validSkillName(ask.Name) || ask.Description == "" || !utf8.ValidString(ask.Description) || utf8.RuneCountInString(ask.Description) > maxDescRunes {
		return Skill{}, errors.Join(ErrInvalidNewSkill, errors.New("use a lowercase skill name of up to 64 characters and a description of up to 1024 characters"))
	}
	if strings.TrimSpace(ask.Markdown) == "" || !utf8.ValidString(ask.Markdown) || len(ask.Markdown) > MaxSkillFileBytes {
		return Skill{}, errors.Join(ErrInvalidNewSkill, errors.New("write the skill's instructions, within 64 KiB"))
	}
	front, err := yaml.Marshal(ask)
	if err != nil {
		return Skill{}, err
	}
	markdown := "---\n" + string(front) + "---\n\n" + strings.TrimSpace(ask.Markdown) + "\n"
	if len(markdown) > MaxSkillFileBytes {
		return Skill{}, errors.Join(ErrInvalidNewSkill, ErrTooLarge)
	}
	if strings.TrimSpace(ownHome) == "" {
		return Skill{}, fs.ErrInvalid
	}
	if err = os.MkdirAll(ownHome, 0700); err != nil {
		return Skill{}, err
	}
	home, err := os.OpenRoot(ownHome)
	if err != nil {
		return Skill{}, err
	}
	defer home.Close()
	parent := filepath.FromSlash(RootCodeaf)
	if err = home.MkdirAll(parent, 0700); err != nil {
		return Skill{}, err
	}
	shelf, err := home.OpenRoot(parent)
	if err != nil {
		return Skill{}, err
	}
	defer shelf.Close()
	if err = shelf.Mkdir(ask.Name, 0700); err != nil {
		return Skill{}, err
	}
	installed := false
	defer func() {
		if !installed {
			_ = shelf.Remove(ask.Name)
		}
	}()
	pending := filepath.Join(ask.Name, ".writing")
	f, err := shelf.OpenFile(pending, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return Skill{}, err
	}
	defer shelf.Remove(pending)
	_, writeErr := f.WriteString(markdown)
	if err = errors.Join(writeErr, f.Close()); err != nil {
		return Skill{}, err
	}
	if err = shelf.Link(pending, filepath.Join(ask.Name, "SKILL.md")); err != nil {
		return Skill{}, err
	}
	installed = true
	return Skill{Name: ask.Name, Description: ask.Description, Dir: filepath.Join(ownHome, parent, ask.Name), Scope: ScopeUser, Root: RootCodeaf}, nil
}
