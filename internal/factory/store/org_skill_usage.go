package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func (st *Store) orgSkillUsagePath(member string) (string, error) {
	if member == "" || filepath.Base(member) != member || factory.NormalizeHandle(member) != member || strings.ContainsAny(member, "/\\:") || member == "." || member == ".." {
		return "", errors.New("invalid member for skill usage")
	}
	return filepath.Join(st.root, "org-skill-usage-"+member+".json"), nil
}

func (st *Store) OrgSkillUsage(member string) ([]factory.OrgSkillUse, error) {
	path, err := st.orgSkillUsagePath(member)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rows []factory.OrgSkillUse
	err = json.Unmarshal(raw, &rows)
	return rows, err
}

func (st *Store) AddOrgSkillUse(member string, use factory.OrgSkillUse) error {
	path, err := st.orgSkillUsagePath(member)
	if err != nil {
		return err
	}
	return st.underLock(path+".lock", func() error {
		rows, err := st.OrgSkillUsage(member)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(rows, func(row factory.OrgSkillUse) bool { return row.Turn == use.Turn }) {
			return nil
		}
		const maxUses = 4096
		rows = append(rows, use)
		raw, err := json.Marshal(rows[max(0, len(rows)-maxUses):])
		if err != nil {
			return err
		}
		return writeAtomic(path, append(raw, '\n'))
	})
}
