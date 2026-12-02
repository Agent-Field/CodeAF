package appwire

import (
	"math"
	"strings"

	"github.com/Agent-Field/codeaf/internal/effort"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/session"
)

const FeatureRoleLibrary = "roles.library"

// FeatureRoleHistory names an engine whose roles carry version and history
// and whose roles.update takes reason.
const FeatureRoleHistory = "roles.history"

// FeatureRoleHistoryReason says roles.update takes reason and history[]
// entries carry it: why the change was made.
const FeatureRoleHistoryReason = "roles.history_reason"

// RoleReasonMost bounds a roles.update reason, in bytes.
const RoleReasonMost = 200

// FeatureRoleChats says roles.list and roles.catalog rows carry chats[], the
// chats roles.start began from each role.
const FeatureRoleChats = "roles.chats"

type RoleSetup struct {
	Effort    string   `json:"effort,omitempty"`
	Posture   string   `json:"posture,omitempty"`
	Folder    string   `json:"folder,omitempty"`
	BudgetUSD *float64 `json:"budget_usd,omitempty"`
	// Skills are the skills a chat started from this role turns on, by name
	// (at most RoleSkillsMost). Hello roles.skills.
	Skills []string `json:"skills,omitempty"`
	// DayBudgetUSD caps what all of this role's chats spend in one local day
	// together; a turn past it is refused before it starts. Hello
	// roles.day_budget.
	DayBudgetUSD *float64 `json:"day_budget_usd,omitempty"`
}

// RoleSkillsMost bounds a role's skill list.
const RoleSkillsMost = 32

// FeatureRoleSkills says a role carries skills: roles.create and
// roles.update take skills, roles read them back, and roles.start turns
// them on in the new chat. It is the same feature as roles.skills, kept as a
// second hello word for clients that ask for it by this name.
const FeatureRoleSkills = "role_skills"

// FeatureRolePostureBlock says a role's saved posture may be "deny" (Block):
// a chat started from it refuses every call the rules do not name, before its
// first turn. A chat's own dial (agents.set_approval_posture) still refuses it.
const FeatureRolePostureBlock = "roles.posture_block"

// RolePosture is a posture a role may save, spelled the engine's way: the
// words a chat's dial takes, plus deny. Block is stricter than any of them.
func RolePosture(word string) (string, bool) {
	if posture, ok := AppApprovalPosture(word); ok {
		return posture, true
	}
	if posture := strings.ToLower(strings.TrimSpace(word)); posture == session.PostureDeny {
		return posture, true
	}
	return "", false
}

type RoleCreate struct {
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
	Model        string `json:"model,omitempty"`
	RoleSetup
}

type RolePatch struct {
	ID           string  `json:"id"`
	Name         *string `json:"name,omitempty"`
	Instructions *string `json:"instructions,omitempty"`
	Model        *string `json:"model,omitempty"`
	Effort       *string `json:"effort,omitempty"`
	Posture      *string `json:"posture,omitempty"`
	Folder       *string `json:"folder,omitempty"`
	// Zero clears a saved cap. Positive amounts set one.
	BudgetUSD *float64 `json:"budget_usd,omitempty"`
	// Skills replaces the role's skill list; [] clears it.
	Skills *[]string `json:"skills,omitempty"`
	// DayBudgetUSD sets the role's day budget; zero clears it.
	DayBudgetUSD *float64 `json:"day_budget_usd,omitempty"`
	// Reason is the person's own words for the change, kept on the role's
	// history (at most 200 bytes).
	Reason string `json:"reason,omitempty"`
}

type RoleStart struct {
	ID         string    `json:"id"`
	Connection string    `json:"connection,omitempty"`
	Ask        CreateAsk `json:"ask"`
}

type RoleShare struct {
	ID         string `json:"id"`
	Connection string `json:"connection"`
}

type RoleLibrary interface {
	RoleShare(RoleShare) (api.OrgLibraryRole, error)
	SharedRoles(string) (api.OrgLibraryRoles, error)
	RoleCreate(RoleCreate) (RoleResult, error)
	RoleCatalog() (RolesResult, error)
	RolePatch(RolePatch) (RoleResult, error)
	RoleStart(RoleStart) (Agent, error)
}

func withRoleLibraryFeature(h Hello, e Engine) Hello {
	if _, ok := e.(RoleLibrary); ok {
		h = withFeature(h, FeatureRoleLibrary)
		h = withFeature(h, FeatureRoleHistory)
		h = withFeature(h, FeatureRoleHistoryReason)
		h = withFeature(h, FeatureRoleSkills)
		h = withFeature(h, FeatureRoleChats)
		h = withFeature(h, FeatureRolePostureBlock)
	}
	if _, ok := e.(RoleBuilder); ok {
		h = withFeature(h, FeatureRoleBuild)
		h = withFeature(h, FeatureRoleBuildFromChat)
	}
	if _, ok := e.(SkillDrafter); ok {
		h = withFeature(h, FeatureSkillsDraft)
	}
	return h
}

func (s RoleSetup) Check() error {
	if s.Effort != "" {
		if _, ok := effort.Parse(s.Effort); !ok {
			return Errorf(CodeBadParams, "choose a valid effort")
		}
	}
	if s.Posture != "" {
		if _, ok := RolePosture(s.Posture); !ok {
			return Errorf(CodeBadParams, "choose a valid approval posture")
		}
	}
	if s.BudgetUSD != nil && (*s.BudgetUSD <= 0 || math.IsNaN(*s.BudgetUSD) || math.IsInf(*s.BudgetUSD, 0)) {
		return Errorf(CodeBadParams, "budget_usd must be positive")
	}
	if s.DayBudgetUSD != nil && (*s.DayBudgetUSD <= 0 || math.IsNaN(*s.DayBudgetUSD) || math.IsInf(*s.DayBudgetUSD, 0)) {
		return Errorf(CodeBadParams, "day_budget_usd must be positive")
	}
	if len(s.Skills) > RoleSkillsMost {
		return Errorf(CodeBadParams, "a role turns on at most %d skills", RoleSkillsMost)
	}
	for _, name := range s.Skills {
		if !plainText(name, SkillNameMax) {
			return Errorf(CodeBadParams, "a skill name is 1–%d bytes on one line", SkillNameMax)
		}
	}
	return nil
}

func roleLibraryMethod[P, R any](call func(RoleLibrary, P) (R, error)) method {
	return typed(func(e Engine, p P) (*R, error) {
		lib, ok := e.(RoleLibrary)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not support saved role setup")
		}
		value, err := call(lib, p)
		return &value, err
	})
}

func init() {
	methods["roles.share"] = roleLibraryMethod(RoleLibrary.RoleShare)
	methods["roles.shared"] = roleLibraryMethod(func(l RoleLibrary, p struct {
		Connection string `json:"connection"`
	}) (api.OrgLibraryRoles, error) {
		return l.SharedRoles(p.Connection)
	})
	methods["roles.create"] = roleLibraryMethod(RoleLibrary.RoleCreate)
	methods["roles.catalog"] = roleLibraryMethod(func(l RoleLibrary, _ struct{}) (RolesResult, error) { return l.RoleCatalog() })
	methods["roles.start"] = roleLibraryMethod(func(l RoleLibrary, p RoleStart) (agentResult, error) {
		r, err := l.RoleStart(p)
		return agentResult{r}, err
	})
}
