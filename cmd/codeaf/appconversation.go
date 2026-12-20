package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/teams"
)

type appRewindConversation interface {
	RewindPoints() []session.RewindPoint
	Transcript() []session.DisplayEntry
	RewindKeep(int) (string, error)
	UndoRewind(string) error
}

func (b *appBackend) ConversationPoints(id string) ([]appwire.ConversationPoint, error) {
	_, live, endLive, err := b.borrowLive(id)
	if err != nil {
		return nil, err
	}
	defer endLive()
	c, ok := live.conn.Conv.(appRewindConversation)
	if !ok {
		return nil, appwire.Errorf(appwire.CodeUnknownMethod, "this engine cannot rewind conversations")
	}
	points, entries := c.RewindPoints(), c.Transcript()
	rows := make([]appwire.ConversationPoint, 0)
	after := 0
	for i := len(points) - 1; i >= 0; i-- {
		p := points[i]
		if !p.Turn {
			continue
		}
		var at time.Time
		if p.Entry < len(entries) {
			at = entries[p.Entry].At
		}
		words := strings.Fields(p.Said)
		if len(words) > 12 {
			words = words[:12]
		}
		rows = append(rows, appwire.ConversationPoint{Point: p.Index, At: at, Words: appClipUTF8(strings.Join(words, " "), 512), TurnsAfter: after})
		after++
		if len(rows) == 1000 {
			break
		}
	}
	return rows, nil
}

func (b *appBackend) RewindConversation(id string, point int) (string, error) {
	a, live, endLive, err := b.borrowLive(id)
	if err != nil {
		return "", err
	}
	defer endLive()
	a.gate.Lock()
	defer a.gate.Unlock()
	c, ok := live.conn.Conv.(appRewindConversation)
	if !ok {
		return "", appwire.Errorf(appwire.CodeUnknownMethod, "this engine cannot keep a rewind for undo")
	}
	token, err := c.RewindKeep(point)
	if err == nil {
		b.resetConversationCount(a, c.Transcript())
	}
	return token, err
}

func (b *appBackend) UndoConversationRewind(id, token string) error {
	a, live, endLive, err := b.borrowLive(id)
	if err != nil {
		return err
	}
	defer endLive()
	a.gate.Lock()
	defer a.gate.Unlock()
	c, ok := live.conn.Conv.(appRewindConversation)
	if !ok {
		return appwire.Errorf(appwire.CodeUnknownMethod, "this engine cannot undo a rewind")
	}
	err = c.UndoRewind(token)
	if err == nil {
		b.resetConversationCount(a, c.Transcript())
	}
	return err
}

// Entry counts are read again after an edit instead of numbering from the old tail.
func (b *appBackend) resetConversationCount(a *appAgent, entries []session.DisplayEntry) {
	users := 0
	for _, e := range entries {
		if e.Role == "user" {
			users++
		}
	}
	b.locked(func() { a.users, a.counted = users, true; a.marks = nil; a.failed = ""; a.failedShown = nil })
}

func (b *appBackend) DebugAgent(id string) (appwire.ConversationDebug, error) {
	_, live, endLive, err := b.borrowLive(id)
	if err != nil {
		return appwire.ConversationDebug{}, err
	}
	defer endLive()
	c, ok := live.conn.Conv.(interface {
		DebugConversation() (string, string, error)
	})
	if !ok {
		return appwire.ConversationDebug{}, appwire.Errorf(appwire.CodeUnknownMethod, "this engine cannot keep a debug record")
	}
	path, message, err := c.DebugConversation()
	return appwire.ConversationDebug{Path: path, Message: message}, err
}

func (b *appBackend) ManualAgent(id, question, clientID string) (uint64, error) {
	text, said := session.ManualCommand(question)
	return b.SendMessage(id, appwire.AgentMessage{Text: text, Said: &said, ClientID: clientID})
}

// Any lifetime marker prevents reopening, including during cleanup. Keep
// honoring a marker left at the top level before a move to the cell layout.
// Callers that need proof of completed cleanup use ConversationDeletionComplete.
func appConversationMarkedDeleted(dir string) (bool, error) {
	if dir == "" {
		return false, os.ErrInvalid
	}
	if _, err := os.Lstat(filepath.Join(dir, teams.ConversationDeletedFile)); !os.IsNotExist(err) {
		return err == nil, err
	}
	state := filepath.Join(dir, cell.StateDir)
	info, err := os.Lstat(state)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, os.ErrInvalid
	}
	_, err = os.Lstat(filepath.Join(state, teams.ConversationDeletedFile))
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

func (b *appBackend) DeleteAgent(id string) error {
	if _, _, hosted := appwire.ParseHostedAgentID(id); hosted {
		return b.deleteHostedAgent(id)
	}
	a, err := b.find(id)
	if err != nil {
		return err
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	b.lockRelease(a)
	defer b.locked(func() { a.releasing = false })
	completed := func() bool {
		var file string
		b.locked(func() {
			if a.liveRemote == nil {
				file = a.transcript
			}
		})
		return session.ConversationDeletionComplete(file, id)
	}
	forget := func() {
		b.release(a)
		b.locked(func() { delete(b.agents, id) })
		b.restMemo.forget(id)
		appRestDisk.forget(id)
	}
	// A previous attempt may have retired the owner before the reply.
	// Reconcile it without opening a deleted journal or sending another erase.
	if completed() {
		forget()
		return nil
	}
	_, live, err := b.heldLiveLocked(a)
	if err != nil {
		return err
	}
	c, ok := live.conn.Conv.(interface{ DeleteOwnConversation() error })
	if !ok {
		return appwire.Errorf(appwire.CodeUnknownMethod, "this engine does not offer permanent deletion")
	}
	// Deletion holds the same service fence as Close until the record and
	// its live handle are gone. A failed stop leaves the record available.
	defer b.fenceAgentServices(id)()
	if err := b.stopAgentServices(id); err != nil {
		return err
	}
	if err := c.DeleteOwnConversation(); err != nil && !completed() {
		// Retire a broken connection so an explicit retry can reopen it.
		if strings.Contains(err.Error(), "this connection is closed") {
			b.release(a)
		}
		return err
	}
	forget()
	return nil
}
