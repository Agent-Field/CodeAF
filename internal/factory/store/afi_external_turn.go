package store

import (
	"database/sql"
	"errors"
	"time"
)

const afiExternalTurnSchema = `
CREATE TABLE IF NOT EXISTS afi_turn_external (
	id TEXT PRIMARY KEY,
	ws TEXT NOT NULL,
	person TEXT NOT NULL,
	chat TEXT NOT NULL,
	turn TEXT NOT NULL,
	deadline TEXT NOT NULL,
	provider TEXT NOT NULL,
	connection TEXT NOT NULL,
	object_id TEXT NOT NULL,
	provider_rev TEXT NOT NULL,
	supports_undo INTEGER NOT NULL,
	UNIQUE (provider, person, connection, object_id)
);
CREATE INDEX IF NOT EXISTS afi_turn_external_scope ON afi_turn_external(ws, person, chat, turn);
`

// TurnExternalObject names a provider object on the original viewer connection.
// ProviderRevision is an opaque conditional-write token and stays server-side.
type TurnExternalObject struct {
	Provider, ConnectionID, ObjectID, ProviderRevision string
	SupportsUndo                                       bool
}

// RecordTurnExternalObject keeps the first receipt if the provider reports the
// same creation again. A repeat cannot change the deadline or revision.
func (st *Store) RecordTurnExternalObject(turn TurnCreation, object TurnExternalObject) (string, error) {
	var id string
	err := st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO afi_turn_external
			(id,ws,person,chat,turn,deadline,provider,connection,object_id,provider_rev,supports_undo) VALUES (?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT (provider,person,connection,object_id) DO NOTHING`,
			turn.ID, turn.WS, turn.Person, turn.Chat, turn.Turn, turn.Deadline.Format(time.RFC3339Nano),
			object.Provider, object.ConnectionID, object.ObjectID, object.ProviderRevision, object.SupportsUndo); err != nil {
			return err
		}
		err := tx.QueryRow(`SELECT id FROM afi_turn_external WHERE ws=? AND person=? AND chat=? AND turn=?
			AND provider=? AND connection=? AND object_id=?`, turn.WS, turn.Person, turn.Chat, turn.Turn,
			object.Provider, object.ConnectionID, object.ObjectID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("this external object is already recorded in another turn")
		}
		return err
	})
	return id, err
}
