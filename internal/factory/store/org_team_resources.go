package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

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

var ErrOrgTeamResourceDenied = errors.New("the team policy does not permit this resource")

// CheckProjectTeamResource intersects a project-owned policy with a caller's
// ordinary permission checks. A personal project carries no team policy.
func (st *Store) CheckProjectTeamResource(ws factory.OrgWorkstream, kind, id string) error {
	if ws.Owner.Kind != factory.ShareToTeam {
		return nil
	}
	policy, err := st.OrgTeamResourcePolicy(ws.Owner.ID)
	if err != nil {
		return err
	}
	if !policy.Allows(kind, id) {
		return ErrOrgTeamResourceDenied
	}
	return nil
}

func (st *Store) JobTeamProject(job int) (factory.OrgWorkstream, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return factory.OrgWorkstream{}, err
	}
	var doc []byte
	err = db.QueryRow(`SELECT w.doc FROM workstreams w, json_each(w.doc,'$.jobs') j
		WHERE j.value=? LIMIT 1`, job).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return factory.OrgWorkstream{}, nil
	}
	if err != nil {
		return factory.OrgWorkstream{}, err
	}
	var ws factory.OrgWorkstream
	err = json.Unmarshal(doc, &ws)
	return ws, err
}

// jobExecutionProject keeps Run as new subject to the original project's
// policy when the new request has no workstream of its own.
func (st *Store) jobExecutionProject(it factory.Item) (factory.OrgWorkstream, error) {
	for {
		ws, err := st.executionProject(it)
		if err != nil || ws.ID != "" || it.FromJob <= 0 || it.FromJob >= it.ID {
			return ws, err
		}
		it, err = st.GetSaved(it.FromJob)
		if errors.Is(err, ErrNotFound) {
			return factory.OrgWorkstream{}, nil
		}
		if err != nil {
			return factory.OrgWorkstream{}, err
		}
	}
}

func (st *Store) executionProject(it factory.Item) (factory.OrgWorkstream, error) {
	ws, err := st.JobTeamProject(it.ID)
	if err != nil {
		return ws, err
	}
	if ws.ID == "" && factory.IsIssueJob(it) && it.Num > 0 {
		all, err := st.Workstreams()
		if err != nil {
			return ws, err
		}
		if id, found := factory.FactoryWorkstreamFor(all, it); found {
			ws = all[id]
		}
	}
	return ws, nil
}

func (st *Store) CheckJobTeamExecution(it factory.Item, pick string) error {
	ws, err := st.jobExecutionProject(it)
	if err != nil {
		return err
	}
	if pick == "" {
		pick = it.SelectedPipeline
	}
	if strings.TrimSpace(it.RunOn) != "" {
		pick = ""
	}
	source, _, isTrigger := factory.SourceKey(it)
	if !isTrigger {
		source = ""
	}
	return st.CheckProjectTeamExecution(ws, factory.RepoOf(it), pick, source)
}

// CheckProjectTeamExecution uses one policy snapshot for all job resources.
func (st *Store) CheckProjectTeamExecution(ws factory.OrgWorkstream, repo, pipeline, source string) error {
	if ws.Owner.Kind != factory.ShareToTeam {
		return nil
	}
	policy, err := st.OrgTeamResourcePolicy(ws.Owner.ID)
	if err != nil {
		return err
	}
	if !policy.Allows("repos", factory.OrgRepositoryResourceID(repo)) ||
		!policy.Allows("pipelines", factory.OrgPipelineResourceID(repo, pipeline)) ||
		source != "" && !policy.Allows("triggers", source) {
		return ErrOrgTeamResourceDenied
	}
	return nil
}
