package main

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/jira"
)

// jiraWireStatus is the connection's status with how often this host's own
// poll reads Jira ([appwire.FactoryJiraStatus.ReadEverySeconds]), said only
// while that poll runs.
func (h *appFactoryHost) jiraWireStatus(id string, st jira.Status) appwire.FactoryJiraStatus {
	out := jiraWireStatus(id, st)
	running, every := h.jiraPollState()
	if !running {
		return out
	}
	if every <= 0 {
		every = factoryPollEvery
	}
	out.ReadEverySeconds = int(every.Seconds())
	return out
}

// jiraPollState says whether this host's own Jira poll runs and how often it
// reads. The lock is released from a defer so a panic a guard absorbs cannot
// leave the loop lock held.
func (h *appFactoryHost) jiraPollState() (running bool, every time.Duration) {
	h.loopMu.Lock()
	defer h.loopMu.Unlock()
	return h.jira.stop != nil, h.jira.every
}
