package main

import (
	"context"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/jira/jirastub"
)

// THE JIRA STATUS SAYS HOW OFTEN THE FACTORY READS (Design 2 F06 "every
// minute"): while its own poll runs, the interval it waits between reads;
// with no poll running (not connected, or disconnected) nothing.
func TestTheJiraStatusSaysHowOftenTheFactoryReads(t *testing.T) {
	s := newLocalSetup(t)
	stub := jirastub.New(jiraStubEmail, jiraStubToken)
	t.Cleanup(stub.Close)
	s.start()
	host, err := s.backend.jiraHost(appLocalID)
	if err != nil {
		t.Fatal(err)
	}
	host.jira.every = 2 * time.Minute
	host.loopMu.Lock()
	host.loopsOn = true
	host.startJiraLocked(func(context.Context) error { return nil })
	host.loopMu.Unlock()

	var off appwire.FactoryJiraStatus
	s.must("factory.jira_status", map[string]any{"factory": appLocalID}, &off)
	if off.ReadEverySeconds != 0 {
		t.Fatalf("a factory not reading Jira says it reads every %ds", off.ReadEverySeconds)
	}
	var on appwire.FactoryJiraStatus
	s.must("factory.jira_connect", jiraConnectParams(stub.URL, jiraStubToken), &on)
	if on.ReadEverySeconds != 120 {
		t.Fatalf("connected: read every %ds, want 120", on.ReadEverySeconds)
	}
	var again appwire.FactoryJiraStatus
	s.must("factory.jira_status", map[string]any{"factory": appLocalID}, &again)
	if again.ReadEverySeconds != 120 {
		t.Fatalf("status: read every %ds, want 120", again.ReadEverySeconds)
	}
	var gone appwire.FactoryJiraStatus
	s.must("factory.jira_disconnect", map[string]any{"factory": appLocalID}, &gone)
	if gone.ReadEverySeconds != 0 {
		t.Fatalf("disconnected, still reading every %ds", gone.ReadEverySeconds)
	}
}
