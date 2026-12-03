package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/skills"
)

func skillCatalogRow(s skills.Skill) appwire.SkillCatalogRow {
	return appwire.SkillCatalogRow{Name: s.Name, Description: s.Description, Source: s.Root, Plugin: s.Plugin, Warning: s.Warning}
}

func (b *appBackend) SkillCatalog() ([]appwire.SkillCatalogRow, error) {
	release, ok := b.actions.reading()
	if !ok {
		return nil, appActionReadsBusy()
	}
	defer release()
	login, err := home.Login()
	if err != nil {
		return nil, appEngineError(err)
	}
	disk, err := skills.Discover(skills.Options{HomeDir: login, OwnHomeDir: home.OwnLogin(login), OmitSize: true})
	if err != nil {
		return nil, appEngineError(err)
	}
	rows := []appwire.SkillCatalogRow{}
	seen := map[string]bool{}
	uses, _ := skills.ReadUses(config.ProfilePath(b.profileDir, ""))
	month := monthStart(time.Now())
	for _, skill := range disk {
		key := strings.ToLower(skill.Name)
		if skill.Shadowed || key == "" || skill.Description == "" || seen[key] {
			continue
		}
		seen[key] = true
		row := skillCatalogRow(skill)
		row.SkillUses = skillUses(uses, skill.Name, month)
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	if scopes, err := skills.Scopes(config.ProfilePath(b.profileDir, "")); err == nil {
		for i := range rows {
			s := scopes[strings.ToLower(rows[i].Name)]
			rows[i].NewChats, rows[i].Scripts = s.NewChats, s.Scripts
			if rows[i].Scripts == "" {
				rows[i].Scripts = skills.ScriptsAsk
			}
		}
	}
	return rows, nil
}

// SkillScopeSet keeps the person's rules for one skill on their shelf.
func (b *appBackend) SkillScopeSet(name string, newChats bool, scripts string) (appwire.SkillCatalogRow, error) {
	rows, err := b.SkillCatalog()
	if err != nil {
		return appwire.SkillCatalogRow{}, err
	}
	for _, row := range rows {
		if !strings.EqualFold(row.Name, name) {
			continue
		}
		kept, err := skills.SetScope(config.ProfilePath(b.profileDir, ""), row.Name, skills.Scope{NewChats: newChats, Scripts: scripts})
		if errors.Is(err, skills.ErrInvalidScope) {
			return appwire.SkillCatalogRow{}, appwire.Errorf(appwire.CodeBadParams, "%s", err)
		}
		if err != nil {
			return appwire.SkillCatalogRow{}, appEngineError(err)
		}
		row.NewChats, row.Scripts = kept.NewChats, kept.Scripts
		return row, nil
	}
	return appwire.SkillCatalogRow{}, appwire.Errorf(appwire.CodeNotFound, "there is no skill %s on your shelf", name)
}

func (b *appBackend) SkillCreate(p skills.NewSkill) (appwire.SkillCatalogRow, error) {
	if err := b.pairingWorkRefusal(); err != nil {
		return appwire.SkillCatalogRow{}, err
	}
	login, err := home.Login()
	if err != nil {
		return appwire.SkillCatalogRow{}, appEngineError(err)
	}
	s, err := skills.Create(home.OwnLogin(login), p)
	switch {
	case errors.Is(err, skills.ErrInvalidNewSkill):
		return appwire.SkillCatalogRow{}, appwire.Errorf(appwire.CodeBadParams, "%s", err)
	case errors.Is(err, os.ErrExist):
		return appwire.SkillCatalogRow{}, appwire.Errorf(appwire.CodeConflict, "a Personal skill with that name already exists")
	case err != nil:
		return appwire.SkillCatalogRow{}, appEngineError(err)
	}
	return skillCatalogRow(s), nil
}

// SkillRead is one skill from the same catalog SkillCatalog lists: the one
// that owns the name, never a shadowed copy.
func (b *appBackend) SkillRead(name string) (appwire.PersonalSkill, error) {
	release, ok := b.actions.reading()
	if !ok {
		return appwire.PersonalSkill{}, appActionReadsBusy()
	}
	defer release()
	login, err := home.Login()
	if err != nil {
		return appwire.PersonalSkill{}, appEngineError(err)
	}
	disk, err := skills.Discover(skills.Options{HomeDir: login, OwnHomeDir: home.OwnLogin(login), OmitSize: true})
	if err != nil {
		return appwire.PersonalSkill{}, appEngineError(err)
	}
	for _, skill := range disk {
		if skill.Shadowed || skill.Description == "" || !strings.EqualFold(skill.Name, name) {
			continue
		}
		read, err := skills.Read(skill.Dir)
		if err != nil {
			return appwire.PersonalSkill{}, appEngineError(err)
		}
		return appwire.PersonalSkill{Name: skill.Name, Source: skill.Root, SkillMD: read.SkillMD, Files: read.Files, FileSizes: read.Sizes, More: read.More,
			Uses: skills.UsesOf(config.ProfilePath(b.profileDir, ""), skill.Name)}, nil
	}
	return appwire.PersonalSkill{}, appwire.Errorf(appwire.CodeNotFound, "there is no skill %s", name)
}

func monthStart(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
}

func skillUses(uses []skills.Use, name string, month time.Time) appwire.SkillUses {
	all, recent, last := skills.UseCount(uses, name, month)
	out := appwire.SkillUses{Uses: all, UsesMonth: recent}
	if !last.IsZero() {
		out.LastUsed = &last
	}
	return out
}

// skillReadFilesMost is how many of a skill's files one read lists.
const skillReadFilesMost = 200

// SkillReadWhole is one Personal skill whole (L09, skills.read): the winning
// folder for its name, read from disk as the catalog finds it.
func (b *appBackend) SkillReadWhole(name string) (appwire.SkillRead, error) {
	release, ok := b.actions.reading()
	if !ok {
		return appwire.SkillRead{}, appActionReadsBusy()
	}
	defer release()
	login, err := home.Login()
	if err != nil {
		return appwire.SkillRead{}, appEngineError(err)
	}
	disk, err := skills.Discover(skills.Options{HomeDir: login, OwnHomeDir: home.OwnLogin(login), OmitSize: true})
	if err != nil {
		return appwire.SkillRead{}, appEngineError(err)
	}
	for _, skill := range disk {
		if skill.Shadowed || !strings.EqualFold(skill.Name, name) {
			continue
		}
		body, err := os.ReadFile(filepath.Join(skill.Dir, "SKILL.md"))
		if err != nil {
			return appwire.SkillRead{}, appEngineError(err)
		}
		out := appwire.SkillRead{SkillCatalogRow: skillCatalogRow(skill), Body: string(body), Version: skillVersion(string(body)), Files: []appwire.SkillFile{}, Recent: []appwire.SkillRecentUse{}}
		_ = filepath.WalkDir(skill.Dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || len(out.Files) >= skillReadFilesMost {
				return fs.SkipDir
			}
			if d.Type()&fs.ModeSymlink != 0 || !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(skill.Dir, path)
			out.Files = append(out.Files, appwire.SkillFile{Path: filepath.ToSlash(rel), Size: info.Size()})
			return nil
		})
		uses, _ := skills.ReadUses(config.ProfilePath(b.profileDir, ""))
		out.SkillUses = skillUses(uses, skill.Name, monthStart(time.Now()))
		for i := len(uses) - 1; i >= 0 && len(out.Recent) < 10; i-- {
			for _, n := range uses[i].Skills {
				if strings.EqualFold(n, skill.Name) {
					out.Recent = append(out.Recent, appwire.SkillRecentUse{At: uses[i].At, Chat: uses[i].Chat})
					break
				}
			}
		}
		return out, nil
	}
	return appwire.SkillRead{}, appwire.Errorf(appwire.CodeNotFound, "no Personal skill is named %q", name)
}

// skillVersion is SKILL.md's frontmatter version, or metadata.version.
func skillVersion(text string) string {
	rest, ok := strings.CutPrefix(strings.TrimLeft(text, "\ufeff"), "---")
	if !ok {
		return ""
	}
	front, _, ok := strings.Cut(rest, "\n---")
	if !ok {
		return ""
	}
	var fm struct {
		Version  any `yaml:"version"`
		Metadata struct {
			Version any `yaml:"version"`
		} `yaml:"metadata"`
	}
	if yaml.Unmarshal([]byte(front), &fm) != nil {
		return ""
	}
	for _, v := range []any{fm.Version, fm.Metadata.Version} {
		if v != nil {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
				return s
			}
		}
	}
	return ""
}
