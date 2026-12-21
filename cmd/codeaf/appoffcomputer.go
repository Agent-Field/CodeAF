package main

import (
	"errors"
	"fmt"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

// ── AN AGENT KEPT OFF THIS COMPUTER THAT STILL REACHES PAST IT ──────────────
//
// The desktop's home Afi, the one in the Afi tab (owner, 2026-12-20): no shell,
// no file or folder hand, nothing that runs a program here, and still the
// person's accounts, the web and memory beside the app's tools and its crew
// verbs ([session.Config.OffComputer]). agents.create's and crews.root.start's
// off_computer mark one as it is made; agents.set_off_computer marks one made
// before ([appBackend.SetOffComputer]). The mark is kept in the app's state
// file by agent id beside app_tools_only and read with it
// ([appBackend.reach]), so it holds at every later open, and a member the
// agent starts as a crew's manager carries it ([appBackend.crewStart]).

// keepOffComputer records that agent id opens off this computer with its
// accounts, the web and memory.
func (b *appBackend) keepOffComputer(id string) error {
	return b.state.write(func(f *appStateFile) error {
		if f.OffComputer == nil {
			f.OffComputer = map[string]bool{}
		}
		f.OffComputer[id] = true
		return nil
	})
}

// SetOffComputer keeps agent id off this computer from now on, as
// agents.create's off_computer would have (appwire's agents.set_off_computer).
// It is [appBackend.SetAppToolsOnly] with the wider belt: the mark is kept
// first, so every later open is off the computer whatever happens next; a
// conversation this process holds open with the computer is let go and opened
// again without it. One that is answering right now is refused as busy with
// the mark already kept; until it is opened again its views say the belt it
// has, and it is opened again with the mark when its reply ends ([beltWider]).
// A conversation already opened off the computer, by either mark, is left as
// it is: an app-tools-only one keeps its narrower belt. A chat another computer
// holds is refused, because its tools are that computer's to set.
func (b *appBackend) SetOffComputer(id string) (appwire.OffComputerSet, error) {
	a, err := b.find(id)
	if err != nil {
		return appwire.OffComputerSet{}, err
	}
	var remote bool
	b.locked(func() { remote = a.hosted != nil || a.liveRemote != nil })
	if remote {
		return appwire.OffComputerSet{}, appwire.Errorf(appwire.CodeBadParams, "off_computer goes with a chat on this computer")
	}
	if err := b.keepOffComputer(id); err != nil {
		return appwire.OffComputerSet{}, appEngineError(err)
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	if _, err := b.rebeltLocked(a); err != nil {
		return appwire.OffComputerSet{}, err
	}
	b.locked(func() { a.view.OffComputer = true })
	return appwire.OffComputerSet{AgentID: id, OffComputer: true}, nil
}

// ── A HELD CONVERSATION WIDER THAN ITS MARK ─────────────────────────────────
//
// A mark kept while the conversation answers (agents.set_off_computer or
// agents.set_app_tools_only refused busy) is in the state file at once, while
// the conversation this process holds still has the belt it was opened with.
// Until it is opened again (review of 2026-12-21):
//
//   - its views say the belt it has, not the mark ([appBackend.heldReach]), so
//     the desk keeps asking for the mark and does not read it as kept;
//   - a crew asks the person before a kept conversation's words reach it, as
//     for any conversation that can use this computer ([appReachesComputer]);
//   - it starts no turn of the app's: a send, a retry or a queued message
//     opens it again with its marks first ([appBackend.startTurnLocked]);
//   - and it is opened again with its marks as soon as its reply ends
//     ([appBackend.sendQueued]), so it does not wait for the next send.

// beltWider reports whether a conversation opened with opened has a wider belt
// than the marks stored for it now.
func beltWider(stored, opened appReach) bool {
	return (stored.appToolsOnly && !opened.appToolsOnly) || (stored.kept() && !opened.kept())
}

// heldReach is how far agent id reaches now: its marks ([appBackend.reach]),
// narrowed to the belt of the conversation this process holds for it when that
// was opened wider. offComputer then says kept by either mark, as a view's
// off_computer does.
func (b *appBackend) heldReach(id string) (appReach, error) {
	stored, err := b.reach(id)
	if err != nil {
		return appReach{}, err
	}
	reach := stored
	b.locked(func() {
		a := b.agents[id]
		if a == nil || a.live == nil || a.hosted != nil || a.liveRemote != nil || !beltWider(stored, a.openedReach) {
			return
		}
		reach = appReach{appToolsOnly: stored.appToolsOnly && a.openedReach.appToolsOnly, offComputer: a.openedReach.kept()}
	})
	return reach, nil
}

// rebeltLocked opens a's held conversation again with its marks when it was
// opened with a wider belt, and reports whether it did. One answering now is
// refused busy; one not held here, or held on another computer, is left
// alone. A mark that cannot be read is its own refusal. Callers hold a.gate.
func (b *appBackend) rebeltLocked(a *appAgent) (bool, error) {
	var id string
	b.locked(func() { id = a.view.ID })
	stored, err := b.reach(id)
	if err != nil {
		return false, err
	}
	var wider, busy bool
	b.locked(func() {
		if a.live == nil || a.hosted != nil || a.liveRemote != nil {
			return
		}
		wider = beltWider(stored, a.openedReach)
		busy = a.live.running || a.live.compacting
	})
	if !wider {
		return false, nil
	}
	if busy {
		return false, appwire.Errorf(appwire.CodeBusy, "this conversation is answering; it is kept off this computer from now on, and opened again that way when its reply ends")
	}
	b.lockRelease(a)
	b.release(a)
	b.locked(func() { a.releasing = false })
	if _, _, err := b.ensureLocked(a); err != nil {
		return false, fmt.Errorf("the conversation is kept off this computer from its next open, and could not be opened again now: %w", err)
	}
	return true, nil
}

var _ appwire.OffComputerSetter = (*appBackend)(nil)

// appKeepMarks is how a conversation the app opens is kept off this computer:
// the launch's two marks, and the app's own marks for every crew member it
// could hand words to, which a kept conversation reads before it asks the
// person (session's team_reach.go).
func appKeepMarks(cfg *session.Config, launch *remote.LaunchShape) {
	if launch != nil {
		cfg.AppToolsOnly = launch.AppToolsOnly
		cfg.OffComputer = launch.OffComputer
	}
	cfg.ReachesComputer = appReachesComputer
}

// appReachesComputer is [session.Config.ReachesComputer] for every
// conversation this process opens: a crew member's conversation can reach
// this computer unless the app keeps it off by either mark
// ([appBackend.reach]). Only a conversation kept off this computer asks it,
// before its words reach another one (session's team_reach.go). With no app
// in this process, or a mark that cannot be read, the member can reach it, so
// the person is asked.
func appReachesComputer(member teamstore.Member) (bool, error) {
	b := appClientToolsBackend.Load()
	if b == nil {
		return true, errNoAppHere
	}
	// A held conversation opened wider than its mark can use this computer
	// until it is opened again ([appBackend.heldReach]).
	r, err := b.heldReach(appMemberAgent(member))
	if err != nil {
		return true, err
	}
	return !r.kept(), nil
}

// errNoAppHere is why a mark cannot be read in a process with no app.
var errNoAppHere = errors.New("no app runs in this process to say whether the conversation is kept off this computer")
