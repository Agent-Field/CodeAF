package appwire

import (
	"math"

	"github.com/Agent-Field/codeaf/internal/effort"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureRoleLibrary = "roles.library"

// FeatureRoleChats says roles.list and roles.catalog rows carry chats[], the
// chats roles.start began from each role.
const FeatureRoleChats = "roles.chats"

// FeatureRoleHistory says roles carry version and history[]: each change
// roles.update saves keeps the version it replaced.
const FeatureRoleHistory = "roles.history"

// FeatureRoleHistoryReason says roles.update takes reason (at most
// RoleReasonMost bytes) and history[] entries carry it as reason: why the
// change that replaced that version was made.
const FeatureRoleHistoryReason = "roles.history_reason"

// RoleReasonMost bounds a roles.update reason, in bytes.
const RoleReasonMost = 200

type RoleSetup struct {
	Effort    string   `json:"effort,omitempty"`
	Posture   string   `json:"posture,omitempty"`
	Folder    string   `json:"folder,omitempty"`
	BudgetUSD *float64 `json:"budget_usd,omitempty"`
	// Skills are the skills (skills.catalog names) a chat started from the
	// role turns on (hello role_skills).
	Skills []string `json:"skills,omitempty"`
}

// FeatureRoleSkills says a role carries skills: roles.create and
// roles.update take skills, roles read them back, and roles.start turns
// them on in the new chat.
const FeatureRoleSkills = "role_skills"

// RoleSkillsMost bounds the skills one role turns on.
const RoleSkillsMost = 32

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
	// Skills replaces the role's skills; an empty list clears them.
	Skills *[]string `json:"skills,omitempty"`
	// Reason says why the change is made; it is kept on the version the
	// change replaces (hello roles.history_reason).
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
		h = withFeature(h, FeatureRoleSkills)
		h = withFeature(h, FeatureRoleChats)
		h = withFeature(h, FeatureRoleHistory)
		h = withFeature(h, FeatureRoleHistoryReason)
	}
	if _, ok := e.(RoleBuilder); ok {
		h = withFeature(h, FeatureRoleBuild)
		h = withFeature(h, FeatureRoleBuildFromChat)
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
		if _, ok := AppApprovalPosture(s.Posture); !ok {
			return Errorf(CodeBadParams, "choose a valid approval posture")
		}
	}
	if s.BudgetUSD != nil && (*s.BudgetUSD <= 0 || math.IsNaN(*s.BudgetUSD) || math.IsInf(*s.BudgetUSD, 0)) {
		return Errorf(CodeBadParams, "budget_usd must be positive")
	}
	if len(s.Skills) > RoleSkillsMost {
		return Errorf(CodeBadParams, "a role turns on at most %d skills", RoleSkillsMost)
	}
	for _, name := range s.Skills {
		if !plainText(name, SkillNameMax) {
			return Errorf(CodeBadParams, "each skill is a name of 1–%d bytes on one line", SkillNameMax)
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
