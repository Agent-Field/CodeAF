package main

// ── codeaf app: PERSONAL'S FOR YOU MARKS ───────────────────────────────────
//
// For you's marks (appwire/inbox_marks.go) are kept where the work lives. An
// organization's are kept by its server; Personal's are kept here, by this
// computer's engine, in <home>/v3/inbox_marks.db: the same table the server
// keeps (factory/store/inbox_marks.go), for the one person this engine is
// for, so they survive a restart and every window reads the same ones. A
// read never makes the file. Every write that succeeds, here or on an
// organization, is told to every window as inbox_marks.changed.

import (
	"errors"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/home"
)

var (
	_ appwire.InboxMarksKeeper   = (*appBackend)(nil)
	_ appwire.InboxMarksNotifier = (*appBackend)(nil)
)

// inboxMarksFile is Personal's marks, made on first use.
func (b *appBackend) inboxMarksFile() (*store.InboxMarksFile, error) {
	b.inboxMarksMu.Lock()
	defer b.inboxMarksMu.Unlock()
	if b.inboxMarksClosed {
		return nil, appwire.Errorf(appwire.CodeClosed, "codeaf is shutting down")
	}
	if b.inboxMarks == nil {
		path := b.inboxMarksPath
		if path == "" {
			path = home.Join("v3", "inbox_marks.db")
		}
		b.inboxMarks = store.OpenInboxMarksFile(path)
	}
	return b.inboxMarks, nil
}

// closeInboxMarks lets go of the file at the backend's end.
func (b *appBackend) closeInboxMarks() {
	b.inboxMarksMu.Lock()
	defer b.inboxMarksMu.Unlock()
	b.inboxMarksClosed = true
	if b.inboxMarks != nil {
		_ = b.inboxMarks.Close()
		b.inboxMarks = nil
	}
}

// InboxMarks is Personal's marks written at or after since (ms; 0 is every
// one), and where the next read starts: just past the newest mark it saw, as
// an organization's server answers. A full read first forgets the marks
// nobody wrote for the activity keep, as an organization's server does; a
// Done still on the Done list is kept.
func (b *appBackend) InboxMarks(since int64) (factory.InboxMarks, error) {
	f, err := b.inboxMarksFile()
	if err != nil {
		return factory.InboxMarks{}, err
	}
	if since == 0 {
		if _, err := f.Prune(b.now().Add(-store.ActivityKeepFor)); err != nil {
			return factory.InboxMarks{}, appEngineError(err)
		}
	}
	marks, err := f.Marks(since)
	if err != nil {
		return factory.InboxMarks{}, appEngineError(err)
	}
	return marks, nil
}

// SetInboxMarks applies one batch to Personal's marks, stamped inside the
// transaction that keeps it (this engine's clock, or just past the newest
// mark), and answers each mark as kept and the stamp.
func (b *appBackend) SetInboxMarks(marks []factory.InboxMarkWrite) (factory.InboxMarks, error) {
	f, err := b.inboxMarksFile()
	if err != nil {
		return factory.InboxMarks{}, err
	}
	kept, err := f.Write(marks, b.now())
	if errors.Is(err, factory.ErrInboxMarks) {
		return factory.InboxMarks{}, appwire.Errorf(appwire.CodeBadParams, "%s", err.Error())
	}
	if err != nil {
		return factory.InboxMarks{}, appEngineError(err)
	}
	return kept, nil
}

// InboxMarksChanged tells every window a write to For you's marks succeeded.
func (b *appBackend) InboxMarksChanged(ev appwire.InboxMarksChanged) {
	b.emit.Emit(appwire.EventInboxMarksChanged, ev)
}
