package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// Open access asks (factory/access_ask.go) are one small file written whole
// under a lock; each change is a person's click.
const accessAsksFile = "access-asks.json"

// AccessAsks reads every open ask; a store that never kept one answers none.
func (st *Store) AccessAsks() (factory.AccessAsks, error) {
	out := factory.AccessAsks{}
	raw, err := os.ReadFile(filepath.Join(st.root, accessAsksFile))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("invalid access asks")
	}
	if out == nil {
		out = factory.AccessAsks{}
	}
	return out, nil
}

// EditAccessAsks changes the asks under the lock; an error keeps them.
func (st *Store) EditAccessAsks(edit func(all factory.AccessAsks) error) error {
	return st.underLock(filepath.Join(st.root, "access-asks.lock"), func() error {
		all, err := st.AccessAsks()
		if err != nil {
			return err
		}
		if err := edit(all); err != nil {
			return err
		}
		raw, err := json.Marshal(all)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, accessAsksFile), append(raw, '\n'))
	})
}
