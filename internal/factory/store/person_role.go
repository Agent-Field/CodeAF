package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const personRoleSchema = `CREATE TABLE IF NOT EXISTS person_roles (
	handle TEXT PRIMARY KEY, role TEXT NOT NULL,
	updated_by TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL DEFAULT ''
)`

// PersonRoles is every member role the operator has named. A person with no
// row is an ordinary member.
func (st *Store) PersonRoles() (map[string]factory.PersonRole, error) {
	roles := map[string]factory.PersonRole{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return roles, err
	}
	var found int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='person_roles'").Scan(&found); err != nil || found == 0 {
		return roles, err
	}
	rows, err := db.Query("SELECT handle, role, updated_by, updated_at FROM person_roles")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var handle string
		var row factory.PersonRole
		if err := rows.Scan(&handle, &row.Role, &row.UpdatedBy, &row.UpdatedAt); err != nil {
			return nil, err
		}
		roles[handle] = row
	}
	return roles, rows.Err()
}

// SetPersonRole records one member's role and who named it.
func (st *Store) SetPersonRole(handle, role, by string, now time.Time) (factory.PersonRole, error) {
	saved := factory.PersonRole{Role: role, UpdatedBy: by, UpdatedAt: now.UTC().Format(time.RFC3339Nano)}
	err := st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(personRoleSchema); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO person_roles (handle,role,updated_by,updated_at) VALUES (?,?,?,?)
			ON CONFLICT(handle) DO UPDATE SET role=excluded.role, updated_by=excluded.updated_by, updated_at=excluded.updated_at`,
			handle, role, by, saved.UpdatedAt)
		return err
	})
	return saved, err
}

// ClearPersonRole forgets a role for a member who left, so a later person
// joining under the same handle starts an ordinary member.
func (st *Store) ClearPersonRole(handle string) error {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return err
	}
	var found int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='person_roles'").Scan(&found); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if found == 0 {
		return nil
	}
	_, err = db.Exec("DELETE FROM person_roles WHERE handle=?", handle)
	return err
}
