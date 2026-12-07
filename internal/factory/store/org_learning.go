package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// The organization's learning policy (factory/org_learning.go) is one small
// file, written whole under a lock; it changes only when the operator clicks.
const orgLearningFile = "org-learning.json"

// OrgLearning reads the policy; a store that never kept one answers off.
func (st *Store) OrgLearning() (factory.OrgLearning, error) {
	var out factory.OrgLearning
	raw, err := os.ReadFile(filepath.Join(st.root, orgLearningFile))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return factory.OrgLearning{}, errors.New("invalid organization learning policy")
	}
	return out, nil
}

// SetOrgLearning replaces the policy.
func (st *Store) SetOrgLearning(next factory.OrgLearning) error {
	return st.underLock(filepath.Join(st.root, "org-learning.lock"), func() error {
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, orgLearningFile), append(raw, '\n'))
	})
}

const orgLearningStateFile = "org-learning-run.json"

// OrgLearningState reads the pending quote and latest run; none answers empty.
func (st *Store) OrgLearningState() (factory.OrgLearningState, error) {
	var out factory.OrgLearningState
	raw, err := os.ReadFile(filepath.Join(st.root, orgLearningStateFile))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return factory.OrgLearningState{}, errors.New("invalid organization learning run")
	}
	return out, nil
}

// EditOrgLearningState changes the quote and run under one lock.
func (st *Store) EditOrgLearningState(edit func(*factory.OrgLearningState) error) (factory.OrgLearningState, error) {
	var out factory.OrgLearningState
	err := st.underLock(filepath.Join(st.root, "org-learning-run.lock"), func() error {
		cur, err := st.OrgLearningState()
		if err != nil {
			return err
		}
		if err := edit(&cur); err != nil {
			return err
		}
		raw, err := json.Marshal(cur)
		if err != nil {
			return err
		}
		out = cur
		return writeAtomic(filepath.Join(st.root, orgLearningStateFile), append(raw, '\n'))
	})
	return out, err
}
