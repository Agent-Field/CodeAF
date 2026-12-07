package session

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// workstreamAfiPage is the page a workstream's conversation (Afi) reads, composed over a
// folder that carries the project's own AGENTS.md so the footer's every line rides.
func workstreamAfiPage(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, agentsFileName), []byte("Keep replies short.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := Config{Workspace: folder, Place: Place{Dir: markedDir(t, "ws-pantry")}}
	config.inWorkstream = config.belongsToWorkstream()
	return renderSystemAt(config, time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC))
}

// People call the folder a project, one piece of work a task and a group of
// tasks a plan. "Workspace" is the engine's word and never theirs, so Afi's
// page never says it outside the one rule that forbids it.
func TestAfisPageSpeaksThePeoplesNounsAndNeverWorkspace(t *testing.T) {
	page := workstreamAfiPage(t)
	if !strings.Contains(page, afiNounsLine) {
		t.Fatal("Afi's page does not name the people's nouns")
	}
	for _, noun := range []string{"project", "task", "plan"} {
		if !regexp.MustCompile(`(?i)\b` + noun + `\b`).MatchString(afiNounsLine) {
			t.Errorf("the nouns line does not name %q", noun)
		}
	}
	if !strings.Contains(page, "at the root of the project") {
		t.Error("the footer does not call the folder the project")
	}
	rest := strings.Replace(page, afiNounsLine, "", 1)
	if found := regexp.MustCompile(`(?i)\bworkspaces?\b`).FindString(rest); found != "" {
		i := regexp.MustCompile(`(?i)\bworkspaces?\b`).FindStringIndex(rest)
		t.Errorf("Afi's page says %q; people say project: %q", found, rest[max(0, i[0]-120):min(len(rest), i[1]+60)])
	}
	if !regexp.MustCompile(`(?i)never .*"workspace"`).MatchString(afiNounsLine) {
		t.Error("the nouns line does not forbid the word workspace in replies")
	}
}
