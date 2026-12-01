package store

import (
	"database/sql"
	"errors"
)

var (
	ErrManualNoteMissing = errors.New("manual memory note not found")
	ErrManualNoteStale   = errors.New("the memory note changed; read it again before saving")
)

// IsManualNote identifies an explicit personal note outside a conversation.
func (m Memory) IsManualNote() bool {
	return m.Owner == OwnerUser && m.Origin == OriginPerson && m.SourceSession == ""
}

// UpdateManualMemoryNote revises a Settings note using the revision last read.
func (s *Store) UpdateManualMemoryNote(id, text string, expected int64) (int64, error) {
	return s.updateMemory(id, text, "", &expected)
}

// ForgetManualMemoryNote tombstones a Settings note using the revision last read.
func (s *Store) ForgetManualMemoryNote(id string, expected int64) error {
	return s.forgetMemory(nil, id, "", &expected)
}

func requireManualMemoryRevision(tx *sql.Tx, id string, expected *int64) error {
	if expected == nil {
		return nil
	}
	var m Memory
	err := tx.QueryRow(`SELECT owner, origin, source_session, status, updated_seq FROM memories WHERE id = ?`, id).
		Scan(&m.Owner, &m.Origin, &m.SourceSession, &m.Status, &m.UpdatedSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrManualNoteMissing
	}
	if err != nil {
		return err
	}
	if !m.IsManualNote() {
		return ErrManualNoteMissing
	}
	if m.UpdatedSeq != *expected || m.Status != MemoryActive {
		return ErrManualNoteStale
	}
	return nil
}
