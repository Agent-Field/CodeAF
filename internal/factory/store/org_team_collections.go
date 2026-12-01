package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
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

// TeamCollectionAccess is the access data read under the collection's commit locks.
type TeamCollectionAccess struct {
	Teams  map[string]bool
	Policy acl.Policy
	Grants map[string][]acl.Grant
}

// SaveOrgTeamCollection holds the membership and policy locks through commit.
// The workstream writer transaction keeps project ownership and access grants
// stable while checking references and committing the collection file.
func (st *Store) SaveOrgTeamCollection(next factory.OrgTeamCollection, rev int, create, remove bool, canSee func(factory.OrgWorkstream, TeamCollectionAccess) bool) (factory.OrgTeamCollection, error) {
	err := st.underLock(filepath.Join(st.root, teamResourceFile+".lock"), func() error {
		return st.underLock(filepath.Join(st.root, teamsLock), func() error {
			teams, err := st.collectionTeams(next.Owner)
			if err != nil {
				return err
			}
			if !teams[next.Team] {
				return ErrOrgTeamResourceDenied
			}
			return st.wsTx(func(tx *sql.Tx) error {
				view, err := readPolicy(tx)
				if err != nil {
					return err
				}
				access := TeamCollectionAccess{Teams: teams, Policy: view, Grants: make(map[string][]acl.Grant)}
				return st.saveTeamCollection(tx, &next, rev, create, remove, access, canSee)
			})
		})
	})
	return next, err
}

func (st *Store) collectionTeams(owner string) (map[string]bool, error) {
	all, err := st.Teams()
	if err != nil {
		return nil, err
	}
	teams := make(map[string]bool)
	for _, row := range all {
		if slices.Contains(row.Members, owner) {
			teams[row.ID] = true
		}
	}
	return teams, nil
}

func checkCollectionProjects(tx *sql.Tx, row factory.OrgTeamCollection, access TeamCollectionAccess, canSee func(factory.OrgWorkstream, TeamCollectionAccess) bool) error {
	for _, id := range row.Projects {
		ws, found, err := readWorkstream(tx, id)
		if err != nil {
			return err
		}
		if !found || ws.Owner.Kind != factory.ShareToTeam || ws.Owner.ID != row.Team || canSee == nil {
			return ErrOrgTeamResourceDenied
		}
		if err := loadCollectionGrants(tx, access.Grants, ws.ID, ws.Parent); err != nil {
			return err
		}
		if !canSee(ws, access) {
			return ErrOrgTeamResourceDenied
		}
	}
	return nil
}

func loadCollectionGrants(tx *sql.Tx, grants map[string][]acl.Grant, ids ...string) error {
	for _, id := range ids {
		if _, loaded := grants[id]; id == "" || loaded {
			continue
		}
		rows, err := tx.Query(`SELECT `+grantColumns+` FROM grants WHERE resource_kind = 'workstream' AND resource_id = ? ORDER BY id`, id)
		if err != nil {
			return err
		}
		grants[id], err = scanGrants(rows)
		if err != nil {
			return err
		}
	}
	return nil
}

func (st *Store) saveTeamCollection(tx *sql.Tx, next *factory.OrgTeamCollection, rev int, create, remove bool, access TeamCollectionAccess, canSee func(factory.OrgWorkstream, TeamCollectionAccess) bool) error {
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
	if err := checkTeamCollectionRevision(current, found, *next, rev, create); err != nil {
		return err
	}
	if err := checkCollectionProjects(tx, *next, access, canSee); err != nil {
		return err
	}
	if found && !create {
		if err := checkCollectionProjects(tx, current, access, canSee); err != nil {
			return err
		}
	}
	if create && found {
		*next = current
		return nil
	}
	next.Revision, next.Deleted = rev+1, remove
	rows[next.ID] = *next
	raw, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(st.root, teamCollectionsFile), append(raw, '\n'))
}

func checkTeamCollectionRevision(current factory.OrgTeamCollection, found bool, next factory.OrgTeamCollection, rev int, create bool) error {
	if create {
		if rev != 0 || found && (current.Deleted || current.Team != next.Team || current.Owner != next.Owner ||
			current.Revision != 1 || current.Name != next.Name || !slices.Equal(current.Projects, next.Projects)) {
			return ErrTeamCollectionRevision
		}
		return nil
	}
	if !found || current.Deleted || current.Team != next.Team {
		return ErrTeamCollectionMissing
	}
	if current.Owner != next.Owner {
		return ErrTeamCollectionOwner
	}
	if current.Revision != rev {
		return ErrTeamCollectionRevision
	}
	return nil
}
