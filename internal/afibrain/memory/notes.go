package memory

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	notes "github.com/Agent-Field/codeaf/internal/store"
)

// Migrated notes are facts "you · note · <text>" keyed by "note:<id>".
const (
	NoteSubject   = "you"
	NotePredicate = "note"
	notePrefix    = "note:"
)

// Note is one of the person's manual memory notes.
type Note struct {
	ID        string
	Text      string
	UpdatedAt time.Time
}

// NotesFromStore keeps the person's active manual notes (Settings notes, not
// ones saved from a conversation or noticed by a model).
func NotesFromStore(memories []notes.Memory) []Note {
	var out []Note
	for _, m := range memories {
		if !m.IsManualNote() || m.Status != notes.MemoryActive {
			continue
		}
		out = append(out, Note{ID: m.ID, Text: m.Text, UpdatedAt: m.UpdatedAt})
	}
	return out
}

// MigrateNotes brings notes in as migrated facts (confidence 1). It is
// idempotent: a note already in with the same text is left alone, a changed
// text supersedes it, a note the person has since edited on the memory page
// keeps their edit, and a note they told Afi to forget stays out. It
// returns how many facts it wrote.
func MigrateNotes(ctx context.Context, st *store.Store, scope afibrain.Scope, ns []Note) (int, error) {
	if !scope.Valid() {
		return 0, afibrain.ErrScopeWall
	}
	wrote := 0
	for _, n := range ns {
		text := strings.TrimSpace(n.Text)
		if strings.TrimSpace(n.ID) == "" || text == "" {
			continue
		}
		cur, err := st.MigratedFact(ctx, scope, notePrefix+n.ID)
		// Same text, or the person has since edited it on the memory page
		// (their edit is newer than the note's text): leave it.
		if err == nil && (cur.Value == text || cur.Origin != afibrain.OriginMigrated) {
			continue
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return wrote, err
		}
		_, err = st.PutMigratedFact(ctx, scope, notePrefix+n.ID, noteFact(text, n.UpdatedAt))
		if errors.Is(err, store.ErrSuppressed) {
			continue
		}
		if err != nil {
			return wrote, err
		}
		wrote++
	}
	return wrote, nil
}

// SyncNoteEdit writes a note's edit through to its fact: the new text
// supersedes the old fact and keeps the note's key. A note that never
// migrated into scope is ErrNotFound.
func SyncNoteEdit(ctx context.Context, st *store.Store, scope afibrain.Scope, noteID, text string) (store.MemoryFact, error) {
	if _, err := st.MigratedFact(ctx, scope, notePrefix+noteID); err != nil {
		return store.MemoryFact{}, err
	}
	return st.PutMigratedFact(ctx, scope, notePrefix+noteID, noteFact(text, time.Time{}))
}

// SyncNoteForget writes a note's forget through: its fact and history are
// hard-deleted and the note cannot migrate back. Forgetting a note that is
// not in memory is a no-op.
func SyncNoteForget(ctx context.Context, st *store.Store, scope afibrain.Scope, noteID string) error {
	cur, err := st.MigratedFact(ctx, scope, notePrefix+noteID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return st.ForgetFact(ctx, scope, cur.ID)
}

func noteFact(text string, updated time.Time) store.MemoryInput {
	in := store.MemoryInput{Subject: NoteSubject, Predicate: NotePredicate, Value: strings.TrimSpace(text), Confidence: 1, Origin: afibrain.OriginMigrated}
	if !updated.IsZero() {
		in.ValidFrom = &updated
	}
	return in
}
