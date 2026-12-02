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
