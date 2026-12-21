package main

// ── AN AGENT THE APP KEEPS OFF THIS COMPUTER ────────────────────────────────
//
// The desktop's Afi conversations work in the app: projects, tasks and their
// files, which the app reads for them through its own tools. agents.create's
// app_tools_only marks one, and the mark is kept here, in the app's state
// file by agent id, so it holds at every later open as well as the first: a
// conversation reopened after a restart must not come back with a shell.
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

// appToolsOnly says agent id opens off this computer: the app marked it, or it
// is a private task chat by its kept mark or its title. It does not ask
// [appBackend.privateTaskChat], which counts an unreadable state file as
// private for the Inbox's sake: here that would take every agent's shell away.
// A private task chat still answers by the title the app gave it.
func (b *appBackend) appToolsOnly(id string) bool {
	var kept, private bool
	_ = b.state.read(func(f *appStateFile) { kept, private = f.AppToolsOnly[id], f.PrivateTaskChats[id] })
	b.locked(func() {
		private = private || (b.agents[id] != nil && b.agents[id].view.Title == privateTaskAfiTitle)
	})
	return kept || private
}
