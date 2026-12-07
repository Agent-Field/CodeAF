package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

const afiSettingsSchema = `
CREATE TABLE IF NOT EXISTS afi_settings (
	ws TEXT NOT NULL,
	person TEXT NOT NULL,
	setting TEXT NOT NULL,
	rev INTEGER NOT NULL,
	doc TEXT NOT NULL,
	PRIMARY KEY(ws,person,setting)
);
CREATE TABLE IF NOT EXISTS afi_permission_audit (
	id TEXT PRIMARY KEY,
	ws TEXT NOT NULL,
	person TEXT NOT NULL,
	rev INTEGER NOT NULL,
	doc TEXT NOT NULL
);
`

var ErrAfiSettingStale = errors.New("Afi settings changed since you read them")

func (st *Store) AfiSetting(ws, person, setting string, dst any) (int, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return 0, err
	}
	var rev int
	var raw []byte
	err = db.QueryRow(`SELECT rev,doc FROM afi_settings WHERE ws=? AND person=? AND setting=?`, ws, person, setting).Scan(&rev, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return rev, json.Unmarshal(raw, dst)
}

func (st *Store) SetAfiSetting(ws, person, setting string, rev int, data any, audit string) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return st.wsTx(func(tx *sql.Tx) error {
		var result sql.Result
		var err error
		if rev == 0 {
			result, err = tx.Exec(`INSERT INTO afi_settings (ws,person,setting,rev,doc) VALUES (?,?,?,1,?) ON CONFLICT DO NOTHING`, ws, person, setting, raw)
		} else {
			result, err = tx.Exec(`UPDATE afi_settings SET rev=rev+1,doc=? WHERE ws=? AND person=? AND setting=? AND rev=?`, raw, ws, person, setting, rev)
		}
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrAfiSettingStale
		}
		if audit != "" {
			_, err = tx.Exec(`INSERT INTO afi_permission_audit (id,ws,person,rev,doc) VALUES (?,?,?,?,?)`, audit, ws, person, rev+1, raw)
		}
		return err
	})
}

// CheckAfiSettingRevision checks an approval's policy in the action transaction.
// An absent setting has revision zero.
func (w TaskWrite) CheckAfiSettingRevision(ws, person, setting string, expected int) error {
	var rev int
	err := w.tx.QueryRow(`SELECT rev FROM afi_settings WHERE ws=? AND person=? AND setting=?`, ws, person, setting).Scan(&rev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if rev != expected {
		return ErrTaskStale
	}
	return nil
}
