package store

import (
	"fmt"
	"strings"
)

// messageRefSchema keeps, for each conversation message a chat journal posted,
// the fingerprint of the transcript message it was posted from. It is a table
// of its own beside the message view rather than a column on it: the view is
// a projection replay rebuilds from events, and this fact belongs to the
// journal that posted the row, not to the event.
const messageRefSchema = `
CREATE TABLE IF NOT EXISTS message_refs (
    seq        INTEGER PRIMARY KEY,
    session_id TEXT NOT NULL,
    ref_key    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS message_refs_session ON message_refs(session_id, seq);
`

// MessageRef is one posted message and the fingerprint of the transcript
// message it came from.
type MessageRef struct {
	Seq int64
	Key string
}

// NoteMessageRef records that the message at seq in session was posted from
// the transcript message whose fingerprint is key.
func (s *Store) NoteMessageRef(seq int64, session, key string) error {
	session, key = strings.TrimSpace(session), strings.TrimSpace(key)
	if seq <= 0 || session == "" || key == "" {
		return fmt.Errorf("note message ref: %w", ErrInvalid)
	}
	_, err := s.db.Exec(`INSERT OR REPLACE INTO message_refs (seq, session_id, ref_key) VALUES (?, ?, ?)`, seq, session, key)
	if err != nil {
		return fmt.Errorf("note message ref: %w", err)
	}
	return nil
}

// MessageRefs answers session's recorded refs, oldest first.
func (s *Store) MessageRefs(session string) ([]MessageRef, error) {
	session = strings.TrimSpace(session)
	if session == "" {
		return nil, nil
	}
	rows, err := s.db.Query(`SELECT seq, ref_key FROM message_refs WHERE session_id = ? ORDER BY seq`, session)
	if err != nil {
		return nil, fmt.Errorf("message refs: %w", err)
	}
	defer rows.Close()
	var out []MessageRef
	for rows.Next() {
		var ref MessageRef
		if err := rows.Scan(&ref.Seq, &ref.Key); err != nil {
			return nil, fmt.Errorf("message refs: %w", err)
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}
