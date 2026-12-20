package main

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/effort"
)

var builtInLibraryRoles = []appwire.Role{
	{ID: "builtin:manager", Name: "Manager", BuiltIn: true, Instructions: "Plan the crew's work, hand out bounded tasks, and check their outcomes. Keep the person informed and ask for decisions that require their approval."},
	{ID: "builtin:builder", Name: "Builder", BuiltIn: true, Instructions: "Carry out the assigned task in its own branch when working in a repository. Run focused checks and report the changes, results, and any remaining risks."},
	{ID: "builtin:checker", Name: "Checker", BuiltIn: true, Instructions: "Verify the result against the brief. Inspect the evidence, run relevant checks, and report any concrete blockers before it lands."},
}

func builtInRole(id string) (appwire.Role, bool) {
	for _, r := range builtInLibraryRoles {
		if r.ID == id {
			return r, true
		}
	}
	return appwire.Role{}, false
}

func (b *appBackend) RoleCatalog() (appwire.RolesResult, error) {
	roles := append([]appwire.Role{}, builtInLibraryRoles...)
	_ = b.crewLayer().read(func(f *appCrewLayerFile) {
		for i := range roles {
			roles[i].Chats = slices.Clone(f.RoleChatLog[roles[i].ID])
		}
	})
	for i := range roles {
		roles[i].Copies = []appwire.RoleCopy{}
	}
	return appwire.RolesResult{Roles: roles}, nil
}

func roleWords(name, instructions, model string) error {
	if name == "" || utf8.RuneCountInString(name) > 200 || strings.ContainsFunc(name, unicode.IsControl) {
		return appwire.Errorf(appwire.CodeBadParams, "choose a role name of up to 200 characters on one line")
	}
	if len(instructions) > 16000 || len(model) > 512 {
		return appwire.Errorf(appwire.CodeBadParams, "the role instructions or model are too long")
	}
	return nil
}

func (b *appBackend) checkedRoleSetup(set appwire.RoleSetup) (appwire.RoleSetup, error) {
	if err := set.Check(); err != nil {
		return set, err
	}
	if set.Effort != "" {
		level, _ := effort.Parse(set.Effort)
		set.Effort = level.String()
	}
	if set.Posture != "" {
		set.Posture, _ = appwire.RolePosture(set.Posture)
	}
	if len(set.Skills) > 0 {
		known := map[string]string{}
		rows, err := b.SkillCatalog()
		if err != nil {
			return set, err
		}
		for _, row := range rows {
			known[strings.ToLower(row.Name)] = row.Name
		}
		var names []string
		for _, name := range set.Skills {
			canon, ok := known[strings.ToLower(strings.TrimSpace(name))]
			if !ok {
				return set, appwire.Errorf(appwire.CodeBadParams, "there is no skill %s", strings.TrimSpace(name))
			}
			if !slices.Contains(names, canon) {
				names = append(names, canon)
			}
		}
		set.Skills = names
	}
	if set.Folder = strings.TrimSpace(set.Folder); set.Folder != "" {
		folder, err := engineWorkspace(set.Folder)
		if err != nil {
			return set, appwire.Errorf(appwire.CodeBadParams, "%s", err)
		}
		set.Folder = folder
	}
	return set, nil
}

func (b *appBackend) RoleCreate(p appwire.RoleCreate) (appwire.RoleResult, error) {
	name, instructions, model := strings.TrimSpace(p.Name), strings.TrimSpace(p.Instructions), strings.TrimSpace(p.Model)
	if err := roleWords(name, instructions, model); err != nil {
		return appwire.RoleResult{}, err
	}
	if instructions == "" {
		return appwire.RoleResult{}, appwire.Errorf(appwire.CodeBadParams, "write the role's instructions")
	}
	setup, err := b.checkedRoleSetup(p.RoleSetup)
	if err != nil {
		return appwire.RoleResult{}, err
	}
	role := appwire.Role{Name: name, Instructions: instructions, Model: model, MadeAt: b.now(), RoleSetup: setup, Copies: []appwire.RoleCopy{}, Version: 1}
	err = b.crewLayer().write(func(f *appCrewLayerFile) error {
		if f.Roles == nil {
			f.Roles = map[string]*appwire.Role{}
		}
		if err := checkRoleName(f, "", name); err != nil {
			return err
		}
		role.ID = f.next("role")
		f.Roles[role.ID] = &role
		return nil
	})
	if err != nil {
		return appwire.RoleResult{}, asRoleError(err)
	}
	return appwire.RoleResult{Role: role}, nil
}

func checkRoleName(f *appCrewLayerFile, id, name string) error {
	for _, r := range f.Roles {
		if r != nil && r.ID != id && strings.EqualFold(r.Name, name) {
			return appwire.Errorf(appwire.CodeConflict, "a role named %s already exists", name)
		}
	}
	return nil
}

func asRoleError(err error) error {
	var wire *appwire.Error
	if asWire(err, &wire) {
		return wire
	}
	return appEngineError(err)
}

func (b *appBackend) RolePatch(p appwire.RolePatch) (appwire.RoleResult, error) {
	role, err := b.updateRole(p)
	return appwire.RoleResult{Role: role}, err
}

func (b *appBackend) RoleStart(p appwire.RoleStart) (appwire.Agent, error) {
	role, err := b.startingRole(p.Connection, p.ID)
	if err != nil {
		return appwire.Agent{}, err
	}
	ask := p.Ask
	empty := strings.TrimSpace(ask.Text) == "" && len(ask.Attachments) == 0
	if ask.Org != "" || ask.Models != nil || ask.AutomaticModels != nil || (empty && p.Connection != "") {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeBadParams, "start the role in a Personal chat with a first message or attachment")
	}
	if ask.BudgetUSD != nil && (*ask.BudgetUSD < 0 || math.IsNaN(*ask.BudgetUSD) || math.IsInf(*ask.BudgetUSD, 0)) {
		return appwire.Agent{}, appwire.Errorf(appwire.CodeBadParams, "budget_usd cannot be negative")
	}
	ask.CreatedBy, err = appwire.CheckCreatedBy(ask.CreatedBy)
	if err != nil {
		return appwire.Agent{}, err
	}
	if err = b.applyRoleSetup(&ask, role); err != nil {
		return appwire.Agent{}, err
	}
	prep, err := b.prepareCreate(ask)
	if err != nil {
		return appwire.Agent{}, err
	}
	// Opening a Personal session must never submit the role by itself.
	// The first Send picks up its recorded role after the composer is filled.
	if !empty {
		prep.roleInstructions = personalRoleInstructions(role)
	}
	agent, launch, err := b.createAgentHeld(prep, "")
	if err != nil {
		return appwire.Agent{}, err
	}
	// The role's skills are on before its first turn. A skill no longer on
	// this computer is skipped; the chat starts without it.
	for _, name := range role.Skills {
		_, _ = b.SetSkill(appwire.SkillSetParams{Agent: agent.ID, Name: name, On: true})
	}
	if p.Connection == "" {
		b.recordRoleChat(role.ID, agent.ID)
		b.noteRoleChat(role.ID, agent.ID)
	}
	launch()
	return agent, nil
}

func personalRoleInstructions(role appwire.Role) string {
	return "You are " + role.Name + ".\n" + role.Instructions
}

// An empty personal role chat has the same first-turn setup as a role
// started with text. Keep the setup out of the visible message and draft.
func (b *appBackend) firstRoleInstructions(chat string) string {
	var instructions string
	_ = b.crewLayer().read(func(f *appCrewLayerFile) {
		for id, chats := range f.RoleChats {
			if slices.Contains(chats, chat) {
				if role := f.Roles[id]; role != nil {
					instructions = personalRoleInstructions(*role)
				} else if role, ok := builtInRole(id); ok {
					instructions = personalRoleInstructions(role)
				}
				break
			}
		}
	})
	return instructions
}

func (b *appBackend) startingRole(connection, id string) (appwire.Role, error) {
	if connection != "" {
		return b.sharedStartingRole(connection, id)
	}
	if role := b.roleNamed(id); role != nil && role.ID == id {
		return *role, nil
	}

	return appwire.Role{}, appwire.Errorf(appwire.CodeNotFound, "there is no role %s", id)
}

func (b *appBackend) applyRoleSetup(ask *appwire.CreateAsk, role appwire.Role) error {
	if role.Folder != "" {
		if ask.Workspace != "" {
			folder, err := engineWorkspace(ask.Workspace)
			if err != nil || folder != role.Folder {
				return appwire.Errorf(appwire.CodeBadParams, "this role starts in its saved folder")
			}
		}
		ask.Workspace = role.Folder
	}
	if role.Model != "" {
		ask.Model = role.Model
	}
	if role.Effort != "" {
		ask.Effort = role.Effort
	}
	if role.Posture != "" {
		ask.ApprovalPosture = role.Posture
	}
	setup, err := b.checkedRoleSetup(appwire.RoleSetup{Effort: ask.Effort, Posture: ask.ApprovalPosture})
	if err != nil {
		return err
	}
	ask.Effort, ask.ApprovalPosture = setup.Effort, setup.Posture
	if role.BudgetUSD != nil {
		folder, err := b.createWorkspace(ask.Workspace)
		if err != nil {
			return appwire.Errorf(appwire.CodeBadParams, "%s", err)
		}
		base, err := config.ProjectFloatAt(folder, b.crewProfile(), config.KeySpendRail)
		if err != nil {
			return appEngineError(err)
		}
		cap := *role.BudgetUSD
		if base > 0 {
			cap = min(cap, base)
		}
		if ask.BudgetUSD != nil && *ask.BudgetUSD > 0 {
			cap = min(cap, *ask.BudgetUSD)
		}
		ask.BudgetUSD = &cap
	}
	return nil
}

func applyRolePatch(r *appwire.Role, p appwire.RolePatch) {
	if p.Effort != nil {
		r.Effort = *p.Effort
	}
	if p.Posture != nil {
		r.Posture = *p.Posture
	}
	if p.Folder != nil {
		r.Folder = *p.Folder
	}
	if p.BudgetUSD != nil {
		r.BudgetUSD = p.BudgetUSD
		if *p.BudgetUSD == 0 {
			r.BudgetUSD = nil
		}
	}
	if p.DayBudgetUSD != nil {
		r.DayBudgetUSD = p.DayBudgetUSD
		if *p.DayBudgetUSD == 0 {
			r.DayBudgetUSD = nil
		}
	}
	if p.Skills != nil {
		r.Skills = nil
		for _, name := range *p.Skills {
			if name = strings.TrimSpace(name); name != "" && !slices.Contains(r.Skills, name) {
				r.Skills = append(r.Skills, name)
			}
		}
	}
}

// noteRoleChat keeps that a chat began from a role (roles.chats); the
// newest RoleChatsMost are kept. A failed write loses only the count.
func (b *appBackend) noteRoleChat(role, agent string) {
	_ = b.crewLayer().write(func(f *appCrewLayerFile) error {
		if f.RoleChatLog == nil {
			f.RoleChatLog = map[string][]appwire.RoleChat{}
		}
		f.RoleChatLog[role] = appendRoleChat(f.RoleChatLog[role], appwire.RoleChat{Agent: agent, At: b.now()})
		return nil
	})
}

func appendRoleChat(list []appwire.RoleChat, c appwire.RoleChat) []appwire.RoleChat {
	list = append(list, c)
	if over := len(list) - appwire.RoleChatsMost; over > 0 {
		list = append([]appwire.RoleChat(nil), list[over:]...)
	}
	return list
}

// keepRoleVersion keeps the role as it was before a change, when the change
// moved anything a role is. It is [recordRoleChange] with no reason given.
func keepRoleVersion(r *appwire.Role, before appwire.Role, at time.Time) {
	recordRoleChange(r, before, "", at)
}

// RoleFromChat is a chat's own setup as an unsaved role draft. Every value is
// the chat's as this engine holds it; a value the chat does not set is left
// for the role to leave unset too. Its skills are the ones attached to the
// chat now, and its limit is the chat's own set per-chat cap, never a raise
// for today and never a limit the chat only inherits.
func (b *appBackend) RoleFromChat(chat string) (appwire.RoleCreate, error) {
	a, endRead, err := b.findCrewOwner(chat)
	if err != nil {
		return appwire.RoleCreate{}, err
	}
	var view appwire.Agent
	b.locked(func() { view = a.view })
	endRead()
	if budget, err := b.budgetRecord(chat); err == nil {
		view.Budget = &budget
	} else {
		view.Budget = nil
	}
	var skills []string
	if _, door, endLive, err := b.skillConversation(chat); err == nil {
		skills = door.AttachedSkills()
		endLive()
	}
	return roleDraftOf(view, skills), nil
}

// roleDraftOf copies a chat's setup, attached skills and own limit into a
// role draft.
func roleDraftOf(view appwire.Agent, skills []string) appwire.RoleCreate {
	out := appwire.RoleCreate{Name: strings.TrimSpace(view.Title), Model: strings.TrimSpace(view.Model)}
	out.Effort = view.Effort
	if view.Approval != nil {
		if posture, ok := appwire.AppApprovalPosture(view.Approval.Posture); ok {
			out.Posture = posture
		}
	}
	out.Folder = strings.TrimSpace(view.Workspace)
	if budget := view.Budget; budget != nil && budget.Source == appwire.BudgetSet && budget.BaseUSD != nil && *budget.BaseUSD > 0 {
		usd := *budget.BaseUSD
		out.BudgetUSD = &usd
	}
	for _, name := range skills {
		name = strings.TrimSpace(name)
		if name == "" || len(out.Skills) == appwire.RoleSkillsMost {
			continue
		}
		if slices.ContainsFunc(out.Skills, func(have string) bool { return strings.EqualFold(have, name) }) {
			continue
		}
		out.Skills = append(out.Skills, name)
	}
	return out
}
