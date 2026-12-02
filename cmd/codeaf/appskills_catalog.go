package main

import (
	"errors"
	"os"
	"sort"
	"strings"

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
	for _, skill := range disk {
		key := strings.ToLower(skill.Name)
		if skill.Shadowed || key == "" || skill.Description == "" || seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, skillCatalogRow(skill))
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
			Uses: skills.UsesOf(config.ProfileDir(), skill.Name)}, nil
	}
	return appwire.PersonalSkill{}, appwire.Errorf(appwire.CodeNotFound, "there is no skill %s", name)
}
