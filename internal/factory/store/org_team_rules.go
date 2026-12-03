package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const orgTeamRulesFile = "org-team-rules.json"

// ErrOrgTeamRulesRevision is a change made against rules that moved.
var ErrOrgTeamRulesRevision = errors.New("read the team's current rules first")

// OrgTeamRules reads every team's rules, by team id.
func (st *Store) OrgTeamRules() (map[string]factory.OrgTeamRules, error) {
	out := map[string]factory.OrgTeamRules{}
	raw, err := os.ReadFile(filepath.Join(st.root, orgTeamRulesFile))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("invalid team rules")
	}
	return out, nil
}

// SetOrgTeamRules replaces one team's rules when revision is the current one.
func (st *Store) SetOrgTeamRules(team string, revision int, next factory.OrgTeamRules) (factory.OrgTeamRules, error) {
	err := st.underLock(filepath.Join(st.root, "org-team-rules.lock"), func() error {
		all, err := st.OrgTeamRules()
		if err != nil {
			return err
		}
		if all[team].Revision != revision {
			return ErrOrgTeamRulesRevision
		}
		next.Revision = revision + 1
		all[team] = next
		raw, err := json.Marshal(all)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, orgTeamRulesFile), append(raw, '\n'))
	})
	return next, err
}
