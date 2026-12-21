package main

import (
	"fmt"

	"github.com/Agent-Field/codeaf/internal/appwire"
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
// the mark already kept; asking again once its reply ends opens it again. A
// conversation already opened off the computer, by either mark, is left as it
// is: an app-tools-only one keeps its narrower belt. A chat another computer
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
	done := appwire.OffComputerSet{AgentID: id, OffComputer: true}
	a.gate.Lock()
	defer a.gate.Unlock()
	var held, off, busy bool
	b.locked(func() {
		a.view.OffComputer = true
		held = a.live != nil
		off = a.openedReach.kept()
		busy = held && (a.live.running || a.live.compacting)
	})
	if !held || off {
		return done, nil
	}
	if busy {
		return appwire.OffComputerSet{}, appwire.Errorf(appwire.CodeBusy, "this conversation is answering; it is kept off this computer from its next open, so ask again when its reply ends")
	}
	b.lockRelease(a)
	b.release(a)
	b.locked(func() { a.releasing = false })
	if _, _, err := b.ensureLocked(a); err != nil {
		return appwire.OffComputerSet{}, fmt.Errorf("the conversation is kept off this computer from its next open, and could not be opened again now: %w", err)
	}
	return done, nil
}

var _ appwire.OffComputerSetter = (*appBackend)(nil)
