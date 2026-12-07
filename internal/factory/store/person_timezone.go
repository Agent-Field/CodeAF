package store

import (
	"database/sql"
	"errors"

	"github.com/Agent-Field/codeaf/internal/factory"
)

var ErrPersonTimeZoneStale = errors.New("your time zone changed; read it again before editing")

const personTimeZoneSchema = `CREATE TABLE IF NOT EXISTS person_time_zones (
	handle TEXT PRIMARY KEY, zone TEXT NOT NULL, rev INTEGER NOT NULL
)`

func (st *Store) PersonTimeZones() (map[string]factory.PersonTimeZone, error) {
	zones := map[string]factory.PersonTimeZone{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return zones, err
	}
	var found int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='person_time_zones'").Scan(&found); err != nil || found == 0 {
		return zones, err
	}
	rows, err := db.Query("SELECT handle, zone, rev FROM person_time_zones")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var handle string
		var row factory.PersonTimeZone
		if err := rows.Scan(&handle, &row.TimeZone, &row.Rev); err != nil {
			return nil, err
		}
		zones[handle] = row
	}
	return zones, rows.Err()
}

func (st *Store) SetPersonTimeZone(handle, zone string, rev int) (factory.PersonTimeZone, error) {
	var saved factory.PersonTimeZone
	err := st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(personTimeZoneSchema); err != nil {
			return err
		}
		current := 0
		if err := tx.QueryRow("SELECT rev FROM person_time_zones WHERE handle=?", handle).Scan(&current); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if current != rev {
			return ErrPersonTimeZoneStale
		}
		saved = factory.PersonTimeZone{TimeZone: zone, Rev: current + 1}
		_, err := tx.Exec(`INSERT INTO person_time_zones (handle,zone,rev) VALUES (?,?,?)
			ON CONFLICT(handle) DO UPDATE SET zone=excluded.zone, rev=excluded.rev`, handle, zone, saved.Rev)
		return err
	})
	return saved, err
}
