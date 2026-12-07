package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const orgSkillScopesFile = "org-skill-scopes.json"

var ErrOrgSkillScopeRevision = errors.New("skill scope revision has changed")

func (st *Store) OrgSkillScopes() (map[string]factory.OrgSkillScope, error) {
	out := make(map[string]factory.OrgSkillScope)
	raw, err := os.ReadFile(filepath.Join(st.root, orgSkillScopesFile))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return nil, errors.New("invalid organization skill scopes")
	}
	return out, nil
}

func (st *Store) SetOrgSkillScope(id string, revision int, next factory.OrgSkillScope) (factory.OrgSkillScope, error) {
	err := st.underLock(filepath.Join(st.root, orgSkillScopesFile+".lock"), func() error {
		scopes, err := st.OrgSkillScopes()
		if err != nil {
			return err
		}
		if scopes[id].Revision != revision {
			return ErrOrgSkillScopeRevision
		}
		next.Revision = revision + 1
		scopes[id] = next
		raw, err := json.Marshal(scopes)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, orgSkillScopesFile), append(raw, '\n'))
	})
	return next, err
}
