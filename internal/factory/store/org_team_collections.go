package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const teamCollectionsFile = "org-team-collections.json"

var (
	ErrTeamCollectionMissing  = errors.New("team collection not found")
	ErrTeamCollectionRevision = errors.New("team collection revision has changed")
	ErrTeamCollectionOwner    = errors.New("only the collection owner can change it")
)

func (st *Store) teamCollections() (map[string]factory.OrgTeamCollection, error) {
	rows := make(map[string]factory.OrgTeamCollection)
	raw, err := os.ReadFile(filepath.Join(st.root, teamCollectionsFile))
	if errors.Is(err, os.ErrNotExist) {
		return rows, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &rows); err != nil || rows == nil {
		return nil, errors.New("invalid team collections")
	}
	return rows, nil
}

func (st *Store) OrgTeamCollections(team string, permittedOnly bool) ([]factory.OrgTeamCollection, error) {
	rows, err := st.teamCollections()
	if err != nil {
		return nil, err
	}
	var policy factory.OrgTeamResourcePolicy
	if permittedOnly {
		policy, err = st.OrgTeamResourcePolicy(team)
		if err != nil {
			return nil, err
		}
	}
	out := []factory.OrgTeamCollection{}
	for _, row := range rows {
		if !row.Deleted && row.Team == team && policy.Allows("collections", row.ID) {
			out = append(out, row)
		}
	}
	return out, nil
}

// SaveOrgTeamCollection checks the collection policy and revision under the
// same lock as policy writes before committing any mutation.
func (st *Store) SaveOrgTeamCollection(next factory.OrgTeamCollection, rev int, create, remove bool) (factory.OrgTeamCollection, error) {
	err := st.underLock(filepath.Join(st.root, teamResourceFile+".lock"), func() error {
		policy, err := st.OrgTeamResourcePolicy(next.Team)
		if err != nil {
			return err
		}
		if !policy.Allows("collections", next.ID) {
			return ErrOrgTeamResourceDenied
		}
		rows, err := st.teamCollections()
		if err != nil {
			return err
		}
		current, found := rows[next.ID]
		if create {
			if rev != 0 {
				return ErrTeamCollectionRevision
			}
			if found {
				if current.Deleted || current.Team != next.Team || current.Owner != next.Owner ||
					current.Revision != 1 || current.Name != next.Name || !slices.Equal(current.Projects, next.Projects) {
					return ErrTeamCollectionRevision
				}
				next = current
				return nil
			}
		} else {
			if !found || current.Deleted || current.Team != next.Team {
				return ErrTeamCollectionMissing
			}
			if current.Owner != next.Owner {
				return ErrTeamCollectionOwner
			}
			if current.Revision != rev {
				return ErrTeamCollectionRevision
			}
		}
		next.Revision = rev + 1
		if remove {
			next.Deleted = true
		}
		rows[next.ID] = next
		raw, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, teamCollectionsFile), append(raw, '\n'))
	})
	return next, err
}
