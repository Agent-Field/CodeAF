package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const orgLibraryQuestionsFile = "org-library-questions.json"

// OrgLibraryQuestions reads the organization's currently open questions.
func (st *Store) OrgLibraryQuestions() (map[string]factory.OrgLibraryQuestion, error) {
	raw, err := os.ReadFile(filepath.Join(st.root, orgLibraryQuestionsFile))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]factory.OrgLibraryQuestion{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]factory.OrgLibraryQuestion{}
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return nil, errors.New("invalid organization Library questions")
	}
	return out, nil
}

// EditOrgLibraryQuestions commits a mutation under the same lock for all writers.
func (st *Store) EditOrgLibraryQuestions(edit func(map[string]factory.OrgLibraryQuestion) error) error {
	return st.underLock(filepath.Join(st.root, "org-library-questions.lock"), func() error {
		rows, err := st.OrgLibraryQuestions()
		if err != nil {
			return err
		}
		if err := edit(rows); err != nil {
			return err
		}
		raw, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, orgLibraryQuestionsFile), append(raw, '\n'))
	})
}
