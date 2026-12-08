package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const profileAppearanceFile = "profile-appearance.json"

var ErrScreenNameTaken = errors.New("that screen name is already in use")

func (st *Store) ProfileAppearances() (map[string]factory.ProfileAppearance, error) {
	rows := make(map[string]factory.ProfileAppearance)
	raw, err := os.ReadFile(filepath.Join(st.root, profileAppearanceFile))
	if errors.Is(err, os.ErrNotExist) {
		return rows, nil
	}
	if err != nil {
		return nil, err
	}
	return rows, json.Unmarshal(raw, &rows)
}

func (st *Store) SetProfileAppearance(handle string, appearance factory.ProfileAppearance, reserved []string) error {
	return st.underLock(filepath.Join(st.root, "profile-appearance.lock"), func() error {
		rows, err := st.ProfileAppearances()
		if err != nil {
			return err
		}
		for _, other := range reserved {
			if other != handle && strings.EqualFold(appearance.ScreenName, other) {
				return ErrScreenNameTaken
			}
		}
		for other, saved := range rows {
			if other != handle && strings.EqualFold(appearance.ScreenName, saved.ScreenName) {
				return ErrScreenNameTaken
			}
		}
		rows[handle] = appearance
		raw, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, profileAppearanceFile), append(raw, '\n'))
	})
}
