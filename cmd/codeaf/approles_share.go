package main

import (
	"context"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const orgLibraryRolesPath = "/v1/library/roles"

func (b *appBackend) RoleShare(p appwire.RoleShare) (api.OrgLibraryRole, error) {
	var shared api.OrgLibraryRole
	if p.Connection == "" || p.ID == "" {
		return shared, appwire.Errorf(appwire.CodeBadParams, "choose a role and an organization")
	}
	role := b.roleNamed(p.ID)
	if role == nil || role.ID != p.ID || role.BuiltIn {
		return shared, appwire.Errorf(appwire.CodeNotFound, "there is no saved role %s", p.ID)
	}
	spec := api.OrgLibraryRoleSpec{Name: role.Name, Instructions: role.Instructions, Model: role.Model, Effort: role.Effort, Posture: role.Posture, BudgetUSD: role.BudgetUSD}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := b.FactoryOrgCall(ctx, p.Connection, appwire.OrgRequest{Method: http.MethodPost, Path: orgLibraryRolesPath, Body: spec}, &shared)
	return shared, err
}

func (b *appBackend) SharedRoles(connection string) (api.OrgLibraryRoles, error) {
	if connection == "" {
		return api.OrgLibraryRoles{}, appwire.Errorf(appwire.CodeBadParams, "choose an organization")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var out api.OrgLibraryRoles
	err := b.FactoryOrgCall(ctx, connection, appwire.OrgRequest{Method: http.MethodGet, Path: orgLibraryRolesPath}, &out)
	return out, err
}

func (b *appBackend) sharedStartingRole(connection, id string) (appwire.Role, error) {
	list, err := b.SharedRoles(connection)
	if err != nil {
		return appwire.Role{}, err
	}
	for _, r := range list.Roles {
		if r.ID == id {
			return appwire.Role{ID: r.ID, Name: r.Name, Instructions: r.Instructions, Model: r.Model, RoleSetup: appwire.RoleSetup{Effort: r.Effort, Posture: r.Posture, BudgetUSD: r.BudgetUSD}}, nil
		}
	}
	return appwire.Role{}, appwire.Errorf(appwire.CodeNotFound, "there is no shared role %s", id)
}
