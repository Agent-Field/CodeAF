package session

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/automation"
)

// Afi's page and an automation's run brief teach the cause marker; an
// ordinary conversation's page does not carry it.
func TestCauseMarkerRuleReachesAfiAndAutomationRuns(t *testing.T) {
	const marker = "[[cause: <kind>:<id>"
	if page := renderSystem(Config{ClientTools: clientToolsFixture(), profile: profileFull}); !strings.Contains(page, marker) {
		t.Fatal("the app conversation's page has no cause marker rule")
	}
	if strings.Contains(renderSystem(Config{}), marker) {
		t.Fatal("an ordinary page carries the cause marker rule")
	}
	brief := automationBrief(automation.Automation{Title: "Inbox tidy", Action: automation.Action{Do: "Archive newsletters."}}, "")
	if !strings.Contains(brief, marker) || !strings.Contains(brief, "pass cause") {
		t.Fatalf("automation brief has no cause marker rule: %s", brief)
	}
}
