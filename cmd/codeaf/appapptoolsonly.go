package main

import (
	"github.com/Agent-Field/codeaf/internal/appwire"
)

// ── AN AGENT THE APP KEEPS OFF THIS COMPUTER ────────────────────────────────
//
// The desktop's Afi conversations work in the app: projects, tasks and their
// files, which the app reads for them through its own tools. agents.create's
// app_tools_only marks one, and the mark is kept here, in the app's state
// file by agent id, so it holds at every later open as well as the first: a
// conversation reopened after a restart must not come back with a shell.
//
// A CONVERSATION MADE BEFORE THE MARK EXISTED IS MARKED LATER, by
// agents.set_app_tools_only ([appBackend.SetAppToolsOnly]): the desktop asks
// for it before it reuses one, so an Afi conversation from an older build does
// not keep the whole belt while its panel says it cannot reach the computer.
//
// A PRIVATE TASK CHAT IS KEPT OFF THE COMPUTER EVEN WITHOUT THE MARK. Those
// were made before the mark existed, by an app that already said they were
// private ([appBackend.privateTaskChat]); they were the conversations that
// searched the home folder in the walkthrough of 2026-12-20, so they are
// closed off by what they already are rather than left to a newer app.

// keepAppToolsOnly records that agent id opens with the app's tools alone.
func (b *appBackend) keepAppToolsOnly(id string) error {
	return b.state.write(func(f *appStateFile) error {
		if f.AppToolsOnly == nil {
			f.AppToolsOnly = map[string]bool{}
		}
		f.AppToolsOnly[id] = true
		return nil
	})
}

// appReach is how far an agent reaches, as the app's state file keeps it: off
// this computer with the app's tools alone, off it with the person's accounts,
// the web and memory as well ([appBackend.SetOffComputer]), or neither. An
// agent marked both ways opens app-tools-only, the narrower.
type appReach struct {
	appToolsOnly bool
	offComputer  bool
}

// kept says the agent is kept off this computer by either mark.
func (r appReach) kept() bool { return r.appToolsOnly || r.offComputer }

// reach reads agent id's marks in one read: the app's two, and a private task
// chat by its kept mark or its title, which opens app-tools-only. It does not
// ask [appBackend.privateTaskChat], which counts an unreadable state file as
// private for the Inbox's sake and says nothing more. A private task chat
// still answers by the title the app gave it.
//
// AN UNREADABLE STATE FILE IS AN ERROR AND NEVER AN UNMARKED AGENT: the marks
// live in that file, so a read that fails cannot say the agent may have the
// computer. Every caller that would hand an agent the computer refuses on it.
// Only an agent already known app-tools-only, the narrowest there is, answers
// through such a failure.
func (b *appBackend) reach(id string) (appReach, error) {
	var r appReach
	var private bool
	err := b.state.read(func(f *appStateFile) {
		r.appToolsOnly, r.offComputer, private = f.AppToolsOnly[id], f.OffComputer[id], f.PrivateTaskChats[id]
	})
	b.locked(func() {
		private = private || (b.agents[id] != nil && b.agents[id].view.Title == privateTaskAfiTitle)
	})
	r.appToolsOnly = r.appToolsOnly || private
	if r.appToolsOnly {
		return r, nil
	}
	if err != nil {
		return appReach{}, appwire.Errorf(appwire.CodeEngine, "codeaf could not read whether this conversation is kept off this computer: %s", err)
	}
	return r, nil
}

// appToolsOnly says agent id opens off this computer with the app's tools
// alone ([appBackend.reach]).
func (b *appBackend) appToolsOnly(id string) (bool, error) {
	r, err := b.reach(id)
	return r.appToolsOnly, err
}

// appToolsOnlyShown is the mark as an agent's view says it: a mark that could
// not be read is left unsaid, because a view claims nothing it does not know.
func (b *appBackend) appToolsOnlyShown(id string) bool {
	marked, err := b.appToolsOnly(id)
	return marked && err == nil
}

// SetAppToolsOnly keeps agent id off this computer from now on, as
// agents.create's app_tools_only would have (appwire's
// agents.set_app_tools_only). The mark is kept first, so every later open is
// off the computer whatever happens next; a conversation this process holds
// open with its whole belt is then let go and opened again, with the app's
// tools alone. One that is answering right now is refused as busy with the
// mark already kept: its reply is not cut off, its views say the belt it has
// until then, and it is opened again off the computer when the reply ends
// (appoffcomputer.go's [beltWider]). A chat another computer holds is
// refused, because its tools are that computer's to set. One another window
// on this computer holds is refused as a conflict with the mark already kept:
// it is not said as kept while that window has it.
func (b *appBackend) SetAppToolsOnly(id string) (appwire.AppToolsOnlySet, error) {
	a, err := b.find(id)
	if err != nil {
		return appwire.AppToolsOnlySet{}, err
	}
	var remote bool
	b.locked(func() { remote = a.hosted != nil || a.liveRemote != nil })
	if remote {
		return appwire.AppToolsOnlySet{}, appwire.Errorf(appwire.CodeBadParams, "app_tools_only goes with a chat on this computer")
	}
	if err := b.keepAppToolsOnly(id); err != nil {
		return appwire.AppToolsOnlySet{}, appEngineError(err)
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	if _, err := b.rebeltLocked(a); err != nil {
		return appwire.AppToolsOnlySet{}, err
	}
	// Another window holding it keeps its belt until it lets it go
	// (appoffcomputer.go's heldReach).
	reach, err := b.heldReach(id)
	if err != nil {
		return appwire.AppToolsOnlySet{}, err
	}
	if !reach.appToolsOnly {
		return appwire.AppToolsOnlySet{}, appwire.Errorf(appwire.CodeConflict, "%s", appMarkHeldElsewhere)
	}
	b.locked(func() { a.view.AppToolsOnly, a.view.OffComputer = true, true })
	return appwire.AppToolsOnlySet{AgentID: id, AppToolsOnly: true}, nil
}

var _ appwire.AppToolsOnlySetter = (*appBackend)(nil)
