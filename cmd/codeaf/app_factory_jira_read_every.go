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
	running, every := func() (bool, time.Duration) {
		h.loopMu.Lock()
		defer h.loopMu.Unlock()
		return h.jira.stop != nil, h.jira.every
	}()
	if !running {
		return out
	}
	if every <= 0 {
		every = factoryPollEvery
	}
	out.ReadEverySeconds = int(every.Seconds())
	return out
}
