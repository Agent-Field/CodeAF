package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const orgLibraryRolesFile = "org-library-roles.json"

func (st *Store) OrgLibraryRoles() ([]factory.OrgLibraryRole, error) {
	raw, err := os.ReadFile(filepath.Join(st.root, orgLibraryRolesFile))
	if errors.Is(err, os.ErrNotExist) {
		return []factory.OrgLibraryRole{}, nil
	}
	if err != nil {
		return nil, err
	}
	var roles []factory.OrgLibraryRole
	if err = json.Unmarshal(raw, &roles); err != nil {
		return nil, err
	}
	return roles, nil
}

func (st *Store) ShareOrgLibraryRole(role factory.OrgLibraryRole, limit int) (factory.OrgLibraryRole, error) {
	err := st.underLock(filepath.Join(st.root, orgLibraryRolesFile+".lock"), func() error {
		roles, err := st.OrgLibraryRoles()
		if err != nil {
			return err
		}
		for _, prior := range roles {
			spec, current := prior.OrgLibraryRoleSpec, role.OrgLibraryRoleSpec
			a, b := spec.BudgetUSD, current.BudgetUSD
			spec.BudgetUSD, current.BudgetUSD = nil, nil
			if prior.By == role.By && spec == current && (a == nil && b == nil || a != nil && b != nil && *a == *b) {
				role = prior
				return nil
			}
		}
		if len(roles) >= limit {
			return ErrOrgLibraryRolesFull
		}
		raw, err := json.Marshal(append(roles, role))
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, orgLibraryRolesFile), append(raw, '\n'))
	})
	return role, err
}

var ErrOrgLibraryRolesFull = errors.New("the organization role catalog is full")
