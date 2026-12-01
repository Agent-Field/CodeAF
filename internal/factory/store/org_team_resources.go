package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const teamResourceFile = "org-team-resources.json"

var ErrOrgTeamResourcesRevision = errors.New("team resource policy revision has changed")

func (st *Store) orgTeamResourcePolicies() (map[string]factory.OrgTeamResourcePolicy, error) {
	out := make(map[string]factory.OrgTeamResourcePolicy)
	raw, err := os.ReadFile(filepath.Join(st.root, teamResourceFile))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return nil, errors.New("invalid organization team resource policies")
	}
	return out, nil
}

func (st *Store) OrgTeamResourcePolicy(team string) (factory.OrgTeamResourcePolicy, error) {
	all, err := st.orgTeamResourcePolicies()
	policy := all[team]
	if policy.Allowed == nil {
		policy.Allowed = make(map[string][]string)
	}
	return policy, err
}

func (st *Store) PatchOrgTeamResourcePolicy(team string, revision int, changes map[string][]string) (factory.OrgTeamResourcePolicy, error) {
	var out factory.OrgTeamResourcePolicy
	err := st.underLock(filepath.Join(st.root, teamResourceFile+".lock"), func() error {
		policies, err := st.orgTeamResourcePolicies()
		if err != nil {
			return err
		}
		out = policies[team]
		if out.Revision != revision {
			return ErrOrgTeamResourcesRevision
		}
		if out.Allowed == nil {
			out.Allowed = make(map[string][]string)
		}
		for kind, ids := range changes {
			if ids == nil {
				delete(out.Allowed, kind)
			} else {
				out.Allowed[kind] = ids
			}
		}
		out.Revision++
		policies[team] = out
		raw, err := json.Marshal(policies)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, teamResourceFile), append(raw, '\n'))
	})
	return out, err
}
