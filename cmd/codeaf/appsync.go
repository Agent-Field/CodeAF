package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/identity"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/syncsetup"
	"github.com/Agent-Field/codeaf/internal/syncwords"
)

const appWindowConflict = "this conversation is open in another codeaf window that the app cannot reach; close it there, or open it in that window"

type appSync struct {
	mu      sync.Mutex
	owed    *syncsetup.Sync
	last    appwire.Sync
	sharing string
	// unshared is the publisher's last count, nil while sync is not on.
	unshared *appwire.SyncUnshared
}

type appSyncFact struct {
	line     string
	location *appwire.Location
	located  bool
}

var (
	_ appwire.Syncer      = (*appBackend)(nil)
	_ appwire.ChatLocator = (*appBackend)(nil)
)

func (*appBackend) ChatLocationsKnown() bool { return true }

// useSyncDrives routes only this assembly's drives to the app. The terminal
// keeps the default desk, including its home notices and FirstRun marker.
func (b *appBackend) useSyncDrives(book *driveBook) {
	b.locked(func() { b.drives = book })
	book.idleCheck = b.idleForRelay
	book.notices = &appDriveNotices{
		savedLocally: func(line string) {
			fmt.Fprintln(os.Stderr, line)
		},
		firstRun: b.syncStarted,
		say:      func(c cell.Cell, line string) { b.syncFact(c, appSyncFact{line: line}) },
		viewer: func(c cell.Cell, viewer syncsetup.Viewer) {
			location := &appwire.Location{Here: false, Line: viewer.Line}
			if viewer.ID != "" {
				location.Holder = &appwire.LocationHolder{ID: viewer.ID, Name: viewer.Name}
			}
			b.syncFact(c, appSyncFact{located: true, location: location})
		},
		driving: func(c cell.Cell) { b.syncFact(c, appSyncFact{located: true}) },
	}
}

// idleForRelay includes queue and steering entries the app has accepted but
// not yet handed to the session. A busy snapshot keeps the existing hold.
func (b *appBackend) idleForRelay(id string) bool {
	if !b.mu.TryLock() {
		return false
	}
	defer b.mu.Unlock()
	for _, a := range b.agents {
		if a.view.ID != id && filepath.Base(session.DirOf(a.transcript)) != id {
			continue
		}
		if !a.gate.TryLock() {
			return false
		}
		a.gate.Unlock()
		return !a.starting && !a.opening && len(a.queue) == 0 && len(a.early) == 0 && (a.live == nil || !a.live.running && a.live.adopting == 0 && len(a.live.asks) == 0)
	}
	return true
}

// syncFact uses the physical folder, rather than assuming the app id and the
// cell id agree. A conversion can start a drive before its new transcript has
// reached hold; those facts wait here until the connection names its folder.
func (b *appBackend) syncFact(c cell.Cell, fact appSyncFact) {
	var found *appAgent
	b.locked(func() {
		if b.syncPending == nil {
			b.syncPending = map[string][]appSyncFact{}
		}
		b.syncPending[c.Root] = append(b.syncPending[c.Root], fact)
		for _, a := range b.agents {
			if dir, ok := session.FolderOf(a.transcript); ok && dir == c.Root {
				found = a
				return
			}
		}
	})
	if found != nil {
		b.flushSync(found)
	}
}

func (b *appBackend) flushSync(a *appAgent) {
	a.syncGate.Lock()
	defer a.syncGate.Unlock()
	var facts []appSyncFact
	b.locked(func() {
		dir, _ := session.FolderOf(a.transcript)
		facts = b.syncPending[dir]
		delete(b.syncPending, dir)
	})
	for _, fact := range facts {
		b.applySyncFact(a, fact)
	}
}

func (b *appBackend) applySyncFact(a *appAgent, fact appSyncFact) {
	if fact.located {
		b.located(a, fact.location)
		return
	}
	kind := appwire.NoticeSync
	b.locked(func() {
		if location := a.view.Location; location != nil && location.Line == fact.line {
			kind = appwire.NoticeMoved
		}
	})
	key := fact.line
	outage := syncwords.IsOutage(fact.line)
	if outage || fact.line == syncwords.Recovered {
		// flushSync holds syncGate, so notice IDs follow the episode order.
		if a.syncOutage == outage {
			return
		}
		a.syncOutage = outage
		if outage {
			a.syncOutageSeq++
		}
		key = fmt.Sprintf("%d:%s", a.syncOutageSeq, fact.line)
	}
	b.sayLocalNotice(a, kind, key, fact.line)
}

func appLocalNoticeID(agent, kind, key string) string {
	return fmt.Sprintf("local-%x", sha256.Sum256([]byte(agent+"\x00"+kind+"\x00"+key)))
}

// sayLocalNotice emits a visible sentence once without writing to the synced
// journal. A viewer's local journal entry would be preserved as unsaved work.
func (b *appBackend) sayLocalNotice(a *appAgent, kind, key, line string) {
	if strings.TrimSpace(line) == "" {
		return
	}
	var entry appwire.Entry
	var say bool
	b.locked(func() {
		id := appLocalNoticeID(a.view.ID, kind, key)
		if a.localNotices[id] {
			return
		}
		if a.localNotices == nil {
			a.localNotices = map[string]bool{}
		}
		a.localNotices[id] = true
		entry = appwire.Entry{ID: id, Agent: a.view.ID, Kind: appwire.EntryNotice, NoticeKind: kind, Quiet: false, Unrecorded: true, At: b.now(), Text: line}
		say = true
	})
	if say {
		b.emit.Emit(appwire.EventEntryAdded, appwire.EntryAdded{Entry: entry})
	}
}

func (b *appBackend) located(a *appAgent, location *appwire.Location) {
	var view appwire.Agent
	changed := false
	b.locked(func() {
		old := a.view.Location
		if old == nil && location == nil {
			return
		}
		// A LIVE VIEW'S FACTS ARE THE LIVE LINK'S: the chat list says where the
		// chat is held, not how this window's view of it stands, so an update
		// from the list keeps what the link last said.
		if a.liveRemote != nil && old != nil && old.Live != nil && location != nil && location.Live == nil && !location.Here {
			kept := *location
			kept.Live = old.Live
			location = &kept
		}
		// A CHAT HELD HERE KEEPS WHAT THE ENGINE LAST SAID OF ITS KEYBOARD: the
		// chat list says where the chat is held, never who is typing in it, so
		// an update from the list lays the fact back over its own word.
		if kb := a.heldKeyboard; kb != nil {
			if location == nil {
				location = &appwire.Location{Here: true, Keyboard: kb}
			} else if location.Here {
				kept := *location
				kept.Keyboard = kb
				location = &kept
			}
		}
		if reflect.DeepEqual(old, location) {
			return
		}
		a.view.Location = location
		view, changed = a.view, true
	})
	if changed {
		b.emit.Emit(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	}
}

func (b *appBackend) syncStarted(s *syncsetup.Sync) {
	guard.Go("app/chats-started", func() { _, _ = b.ListChats() })
	b.sync.mu.Lock()
	defer b.sync.mu.Unlock()
	if _, owed := s.PeekFirstRun(); owed {
		b.sync.owed = s
	}
	b.syncChangedLocked()
}

// syncStatusLocked is a local read. In particular it neither opens Sync nor
// creates an identity, starts a drive or contacts a relay.
func (b *appBackend) syncStatusLocked() appwire.Sync {
	state := appwire.Sync{Mode: appwire.SyncQuiet, Relay: appRelay(b.relayHome())}
	switch {
	case state.Relay.Off:
		state.Mode, state.Reason = appwire.SyncOff, appSyncOff
	case !cell.Available():
		state.Mode, state.Reason = appwire.SyncUnavailable, cell.UnavailableReason()
	case syncsetup.MayTalk(b.relayHome()):
		state.Mode = appwire.SyncOn
		state.Reason = b.sync.sharing
		state.Unshared = b.sync.unshared
		if id, err := identity.Load(b.relayHome()); err == nil {
			storage := &appwire.SyncStorage{State: syncsetup.StorageState(b.relayHome(), state.Relay.URL, id.ID())}
			storage.UsedBytes, storage.LimitBytes = syncsetup.StorageUsage(b.relayHome(), state.Relay.URL, id.ID())
			if storage.State == "off" {
				storage.LiveTransfer = syncsetup.LiveTransferForHome(b.relayHome())
				storage.RequestCode = id.ID()
				if syncsetup.IsHostedRelay(state.Relay.URL) {
					storage.RequestURL = syncsetup.StorageRequestLink(id.ID())
				}
			}
			state.Storage = storage
		}
	}
	if b.sync.owed != nil {
		if line, owed := b.sync.owed.PeekFirstRun(); owed {
			state.Disclosure = &appwire.SyncDisclosure{ID: appLocalNoticeID(b.sync.owed.Home, appwire.NoticeSync, syncsetup.FirstRunLine), Text: line}
		} else {
			b.sync.owed = nil
		}
	}
	return state
}

// sharingStatus uses the existing sync event so background progress and errors
// are visible even when none of the chats being shared has been opened.
func (b *appBackend) sharingStatus(line string) {
	b.sync.mu.Lock()
	defer b.sync.mu.Unlock()
	b.sync.sharing = line
	b.syncChangedLocked()
}

// noteUnshared files the publisher's count of the chats not shared yet; nil
// says sync is not on. A count that did not change emits nothing.
func (b *appBackend) noteUnshared(u *syncsetup.Unshared) {
	var wire *appwire.SyncUnshared
	if u != nil {
		wire = &appwire.SyncUnshared{Total: u.Total(), Waiting: u.Waiting, Failing: u.Failing, KeptHere: u.KeptHere}
	}
	b.sync.mu.Lock()
	defer b.sync.mu.Unlock()
	if reflect.DeepEqual(b.sync.unshared, wire) {
		// Nothing of its own to say: the status is not checked here, so a
		// count that stayed absent does not emit an unrelated change first.
		return
	}
	b.sync.unshared = wire
	b.syncChangedLocked()
}

func (b *appBackend) SyncStatus() (appwire.Sync, error) {
	b.sync.mu.Lock()
	defer b.sync.mu.Unlock()
	return b.syncChangedLocked(), nil
}

func (b *appBackend) syncChangedLocked() appwire.Sync {
	state := b.syncStatusLocked()
	old := b.sync.last
	sameDisclosure := old.Disclosure == nil && state.Disclosure == nil || old.Disclosure != nil && state.Disclosure != nil && *old.Disclosure == *state.Disclosure
	if old.Mode != state.Mode || old.Reason != state.Reason || !sameDisclosure || !reflect.DeepEqual(old.Relay, state.Relay) || !reflect.DeepEqual(old.Unshared, state.Unshared) || !reflect.DeepEqual(old.Storage, state.Storage) {
		b.sync.last = state
		b.emit.Emit(appwire.EventSyncChanged, appwire.SyncChanged{Sync: state})
	}
	return state
}

func (b *appBackend) AcknowledgeSync(id string) error {
	b.sync.mu.Lock()
	defer b.sync.mu.Unlock()
	state := b.syncStatusLocked()
	if state.Disclosure == nil || state.Disclosure.ID != id {
		return appwire.Errorf(appwire.CodeNotFound, "that sync disclosure is not waiting to be shown")
	}
	told, err := b.sync.owed.AcknowledgeFirstRun()
	if err != nil {
		return appEngineError(err)
	}
	b.syncChangedLocked()
	if !told {
		return appwire.Errorf(appwire.CodeNotFound, "that sync disclosure is not waiting to be shown")
	}
	return nil
}

func appLocationRefusal(location *appwire.Location) error {
	// A LIVE VIEW IS NEVER A REFUSAL: the chat is held elsewhere on purpose and
	// is worked from here through the live door, which says for itself, per
	// call, whether the person may type (app_live_open.go).
	if location == nil || location.Here || location.Live != nil {
		return nil
	}
	return &appwire.Error{Code: appwire.CodeConflict, Message: location.Line, Detail: appwire.HeldElsewhere{Kind: "held_elsewhere", Holder: location.Holder}}
}

func (b *appBackend) knownWorkRefusal(a *appAgent) error {
	if err := b.pairingWorkRefusal(); err != nil {
		return err
	}
	var refusal error
	b.locked(func() {
		if a.windowMoved {
			refusal = appwire.Errorf(appwire.CodeConflict, "%s", appWindowConflict)
		} else {
			refusal = appLocationRefusal(a.view.Location)
		}
	})
	return refusal
}

// refreshWorkRefusal lets a person's next send recover a released source chat.
// Other work doors retain their cached refusal, so a known viewer does not pay
// a relay round trip for each task, queue or remote-action check.
func (b *appBackend) refreshWorkRefusal(a *appAgent) error {
	refusal := b.knownWorkRefusal(a)
	if refusal == nil {
		return nil
	}
	if err := b.pairingWorkRefusal(); err != nil {
		return err
	}
	var transcript string
	var drives *driveBook
	var moved bool
	b.locked(func() { transcript, drives, moved = a.transcript, b.drives, a.windowMoved })
	dir, folder := session.FolderOf(transcript)
	if moved || drives == nil || !folder {
		return refusal
	}
	readDrive := func() *liveDrive {
		drives.mu.Lock()
		defer drives.mu.Unlock()
		return drives.drive[filepath.Base(dir)]
	}
	live := readDrive()
	if live == nil || live.started() == nil {
		return refusal
	}
	drive := live.started()
	within := driveWorkWithin
	if drive.IdleReleased() {
		within = executor.TakeBackWithin
	}
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	if _, err := drive.ConfirmWork(ctx); err != nil {
		if current := drive.Gate(); current != nil && drive.IdleReleased() {
			return appEngineError(current)
		}
		return refusal
	}
	if err := drive.Gate(); err != nil {
		return appEngineError(err)
	}
	return b.knownWorkRefusal(a)
}

// idleWorkRefusal lets every work door take back a voluntarily released chat.
// Other viewers retain their cached held-elsewhere refusal.
func (b *appBackend) idleWorkRefusal(a *appAgent) error {
	if err := b.knownWorkRefusal(a); err != nil {
		var transcript string
		var drives *driveBook
		b.locked(func() { transcript, drives = a.transcript, b.drives })
		dir, folder := session.FolderOf(transcript)
		if drives == nil || !folder {
			return err
		}
		live := drives.renewalsOf(filepath.Base(dir))
		if live == nil || live.started() == nil || !live.started().IdleReleased() {
			return err
		}
		if err := b.refreshWorkRefusal(a); err != nil {
			return err
		}
	}
	return nil
}

// workAllowed checks admission before handing work to an open conversation.
// Callers hold a.gate, never b.mu across I/O.
func (b *appBackend) workAllowed(a *appAgent) error {
	if err := b.idleWorkRefusal(a); err != nil {
		return err
	}
	var transcript string
	var drives *driveBook
	b.locked(func() { transcript, drives = a.transcript, b.drives })
	dir, folder := session.FolderOf(transcript)
	if drives != nil && folder {
		if gate := driveWorkGate(drives.renewalsOf(filepath.Base(dir))); gate != nil {
			if err := gate(); err != nil {
				return appEngineError(err)
			}
		}
	}
	var live *appLive
	b.locked(func() { live = a.live })
	if live != nil {
		if door, ok := live.conn.Conv.(interface{ CheckWork() error }); ok {
			if err := door.CheckWork(); err != nil {
				return appEngineError(err)
			}
		}
	}
	return b.knownWorkRefusal(a)
}

// openingNotices retains the engine welcome, including one line per command
// interrupted by a crash. The ordinal distinguishes identical command lines.
func (b *appBackend) openingNotices(a *appAgent, conn *appConn) {
	note := conn.Note
	for i, line := range conn.Interrupted {
		b.sayLocalNotice(a, appwire.NoticeInterrupted, fmt.Sprintf("%d:%s", i, line), line)
		note = strings.Replace(note, line, "", 1)
	}
	for i, line := range strings.Split(note, "\n") {
		b.sayLocalNotice(a, "", fmt.Sprintf("%d:%s", i, line), line)
	}
	if conn.OlderModels {
		b.sayLocalNotice(a, "", "older-host-models", appOlderHostModels)
	}
}

// moveWindow runs outside the standing lane so finishing can join that lane.
// A takeover stops the owned conversation with the terminal's stop cause;
// EventMoved only detaches a view of a conversation still running elsewhere.
func (b *appBackend) moveWindow(id string, live *appLive, takeover bool, line string) {
	a, err := b.find(id)
	if err != nil {
		return
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	mine := false
	b.locked(func() {
		if a.live != live {
			return
		}
		a.live, a.windowMoved = nil, true
		a.lastLive = b.now()
		// Its conversation's open questions go with the window; the new
		// holder's presence says them now.
		b.dropAsksLocked(a.view.ID, live.asks)
		a.view.State = appwire.StateIdle
		live.stopping, mine = true, true
	})
	if !mine {
		return
	}
	if strings.TrimSpace(line) == "" {
		line = session.TakeoverWord
	}
	b.located(a, &appwire.Location{Here: false, Line: line})
	b.sayLocalNotice(a, appwire.NoticeMoved, line, line)
	if takeover {
		if door, ok := live.conn.Conv.(interface{ InterruptFor(session.StopDoor) }); ok {
			door.InterruptFor(session.StopByTakeover)
		} else {
			live.conn.Conv.Interrupt()
		}
	}
	b.finish(live)
	b.forgetAsksOf(id, live)
}

func (b *appBackend) windowMoved(id string, live *appLive, takeover bool, line string) {
	guard.Go("app/chat-moved", func() { b.moveWindow(id, live, takeover, line) })
}
