package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/guard"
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
// holds is refused, because its tools are that computer's to set. One another
// window on this computer holds is refused as a conflict with the mark already
// kept: it is not said as kept while that window has it.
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
	// ANOTHER WINDOW HOLDING IT KEEPS THE BELT IT OPENED IT WITH, so the mark
	// is not said as kept until that window lets it go ([appBackend.heldReach]).
	reach, err := b.heldReach(id)
	if err != nil {
		return appwire.OffComputerSet{}, err
	}
	if !reach.kept() {
		return appwire.OffComputerSet{}, appwire.Errorf(appwire.CodeConflict, "%s", appMarkHeldElsewhere)
	}
	b.locked(func() { a.view.OffComputer = true })
	return appwire.OffComputerSet{AgentID: id, OffComputer: true}, nil
}

// appMarkHeldElsewhere is the refusal to say a mark holds while another window
// has the conversation open with the belt it opened it with.
const appMarkHeldElsewhere = "this conversation is open in another codeaf window, which can still use this computer; it is kept off this computer once that window lets it go"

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
//     ([appBackend.sendQueued]), so it does not wait for the next send. A
//     reply that ends with work it waits on still running (a task, a quick
//     task, a process), an adopted steer or a compaction keeps it held until
//     that settles, and it is opened again then ([appBackend.rebeltSettled]).
//
// A CONVERSATION ANOTHER PROCESS HOLDS (a host, a terminal, the team-resume
// door) has the belt that process opened it with, which the app cannot read.
// While it is held there and not here, its views and a crew count it as one
// that can use this computer, whatever its marks say; a conversation held in
// this process by something other than the app says the belt it was built
// with.

// beltWider reports whether a conversation opened with opened has a wider belt
// than the marks stored for it now.
func beltWider(stored, opened appReach) bool {
	return (stored.appToolsOnly && !opened.appToolsOnly) || (stored.kept() && !opened.kept())
}

// heldReach is how far agent id reaches now: its marks ([appBackend.reach]),
// narrowed to the belt of the conversation as it is held now when that was
// opened wider: by this app, by something else in this process, or by another
// process, whose belt is unknown and so counts as the whole one. offComputer
// then says kept by either mark, as a view's off_computer does.
func (b *appBackend) heldReach(id string) (appReach, error) {
	return b.heldReachAt(id, "")
}

// heldReachAt is [appBackend.heldReach] for a conversation whose transcript
// the caller knows, when the app holds no record of it.
func (b *appBackend) heldReachAt(id, transcript string) (appReach, error) {
	stored, err := b.reach(id)
	if err != nil {
		return appReach{}, err
	}
	if !stored.kept() {
		return stored, nil
	}
	var mine, remote bool
	var opened appReach
	b.locked(func() {
		a := b.agents[id]
		if a == nil {
			return
		}
		mine, remote = a.live != nil, a.hosted != nil || a.liveRemote != nil
		opened = a.openedReach
		if a.transcript != "" {
			transcript = a.transcript
		}
	})
	switch {
	case remote:
		return stored, nil
	case mine:
		return narrowedReach(stored, opened), nil
	}
	if held, ok := heldElsewhere(transcript); ok {
		return narrowedReach(stored, held), nil
	}
	return stored, nil
}

// narrowedReach is stored narrowed to held, when held is the wider belt.
func narrowedReach(stored, held appReach) appReach {
	if !beltWider(stored, held) {
		return stored
	}
	return appReach{appToolsOnly: stored.appToolsOnly && held.appToolsOnly, offComputer: held.kept()}
}

// heldElsewhere is the belt of a conversation the app does not hold, while
// something else holds it: the marks it was built with when that is in this
// process, and none (the whole belt) when it is another process.
func heldElsewhere(transcript string) (appReach, bool) {
	if transcript == "" {
		return appReach{}, false
	}
	if agent, ok := session.LiveAgentFor(transcript); ok {
		tools, off := agent.Belt()
		return appReach{appToolsOnly: tools, offComputer: off}, true
	}
	if session.InUse(transcript) {
		return appReach{}, true
	}
	return appReach{}, false
}

// rebeltLocked opens a's held conversation again with its marks when it was
// opened with a wider belt, and reports whether it did. One answering now, or
// waiting on work it started, is refused busy and stays held; one not held
// here, or held on another computer, is left alone. A mark that cannot be read
// is its own refusal. Callers hold a.gate.
func (b *appBackend) rebeltLocked(a *appAgent) (bool, error) {
	var id string
	b.locked(func() { id = a.view.ID })
	stored, err := b.reach(id)
	if err != nil {
		return false, err
	}
	var wider bool
	var live *appLive
	b.locked(func() {
		if a.live == nil || a.hosted != nil || a.liveRemote != nil {
			return
		}
		live = a.live
		wider = beltWider(stored, a.openedReach)
	})
	if !wider {
		return false, nil
	}
	if err := b.beltBusy(a, live); err != nil {
		return false, err
	}
	// LETTING GO WAITS FOR READERS WITH a.gate OPEN, so a turn, a pass or an
	// adopted steer may have started meanwhile: it is asked again, and a
	// conversation that became busy stays held.
	b.lockRelease(a)
	if err := b.beltBusy(a, live); err != nil {
		b.locked(func() { a.releasing = false })
		return false, err
	}
	b.release(a)
	b.locked(func() { a.releasing = false })
	if _, _, err := b.ensureLocked(a); err != nil {
		return false, fmt.Errorf("the conversation is kept off this computer from its next open, and could not be opened again now: %w", err)
	}
	return true, nil
}

// beltBusy is why live may not be let go to be opened again now, nil when it
// may: it is no longer a's, a turn, a compaction or an adopted steer runs on
// it, or a task, quick task or process it waits on is still running.
func (b *appBackend) beltBusy(a *appAgent, live *appLive) error {
	var gone, busy bool
	b.locked(func() {
		gone = a.live != live
		busy = live.running || live.compacting || live.adopting > 0
	})
	if gone || busy {
		return appwire.Errorf(appwire.CodeBusy, "this conversation is answering; it is kept off this computer from now on, and opened again that way when its reply ends")
	}
	if !appLiveWorkSettled(live) {
		return appwire.Errorf(appwire.CodeBusy, "this conversation has work running; it is kept off this computer from now on, and opened again that way when that work ends")
	}
	return nil
}

// rebeltSettled opens a's held conversation again with its marks once what
// kept it held has settled (a compaction, a task, a process), and sends what
// was queued behind it, as a reply's end does ([appBackend.sendQueued]). It
// runs on its own goroutine, so a lane that calls it never waits on a.gate.
func (b *appBackend) rebeltSettled(a *appAgent, live *appLive) {
	guard.Go("app/rebelt", func() {
		var id string
		var opened appReach
		skip := false
		b.locked(func() {
			skip = a.live != live || a.hosted != nil || a.liveRemote != nil
			id, opened = a.view.ID, a.openedReach
		})
		if skip {
			return
		}
		if stored, err := b.reach(id); err != nil || !beltWider(stored, opened) {
			return
		}
		b.sendQueued(a, live)
	})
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
// before its words reach another one (session's team_reach.go), and a
// conversation that can use this computer asks it before it reads a member's
// question in its digest. With no app in this process the app's state file
// speaks for the marks, as it does for the team-resume door
// ([appKeptHeadless]): a member it marks by neither, nor by title, can reach
// this computer. Any other member with no app here, or a mark that cannot be
// read, is unknown: the kept side asks the person, and a digest keeps the
// question back.
//
// A MEMBER THAT NAMES ONLY A CONVERSATION ID, a key with no path and no file,
// is that conversation by id (review round 6): the maker of a team, read by its
// own marks when it is in no team now ([appMemberByID]).
func appReachesComputer(member teamstore.Member) (bool, error) {
	b := appClientToolsBackend.Load()
	if id, ok := appMemberByID(member); ok {
		var r appReach
		var err error
		if b == nil {
			r, err = appStateReach(id, "")
		} else {
			r, err = b.heldReachAt(id, "")
		}
		if err != nil {
			return true, err
		}
		return !r.kept(), nil
	}
	if b == nil {
		if member.File != "" && appKeptHeadless(member.File) == nil {
			return true, nil
		}
		return true, errNoAppHere
	}
	// A held conversation opened wider than its mark can use this computer
	// until it is opened again, and so can one another process holds
	// ([appBackend.heldReach]).
	r, err := b.heldReachAt(appMemberAgent(member), member.File)
	if err != nil {
		return true, err
	}
	return !r.kept(), nil
}

// appMemberByID is the conversation id a member names when it names only
// that: no file, and a key that is no path.
func appMemberByID(member teamstore.Member) (string, bool) {
	key := strings.TrimSpace(member.Key)
	if strings.TrimSpace(member.File) != "" || key == "" || strings.ContainsAny(key, `/\`) || key == "." || key == ".." {
		return "", false
	}
	return key, true
}

// errNoAppHere is why a mark cannot be read in a process with no app.
var errNoAppHere = errors.New("no app runs in this process to say whether the conversation is kept off this computer")
