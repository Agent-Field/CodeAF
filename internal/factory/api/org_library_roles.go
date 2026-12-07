package api

import "github.com/Agent-Field/codeaf/internal/factory"

type OrgLibraryRoleSpec = factory.OrgLibraryRoleSpec
type OrgLibraryRole = factory.OrgLibraryRole
type OrgLibraryRoles struct {
	Roles []OrgLibraryRole `json:"roles"`
}
