package session

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/exec/bare"
	"github.com/Agent-Field/codeaf/internal/skills"
)

// A skill the person turned scripts off for cannot be run through the shell,
// even when the model ignores the note in its skills block; any other
// command runs as before.
func TestShellRefusesAScriptsOffSkillsFolder(t *testing.T) {
	shelf := openTestBrain(t)
	folder := agentskillsShelfSkill(t, shelf, "deploy-helper", "deploys the app")
	profile := t.TempDir()
	if _, err := skills.SetScope(profile, "deploy-helper", skills.Scope{Scripts: skills.ScriptsDisabled}); err != nil {
		t.Fatal(err)
	}
	agent := &Agent{config: Config{Skills: shelf, ProfileDir: profile, Workspace: t.TempDir()}}
	ran := 0
	bash := agent.skillScriptsGuardedBash(bare.Tool{Name: "bash", Execute: func(context.Context, json.RawMessage) (string, bool, error) {
		ran++
		return "ok", false, nil
	}})
	dir := folder
	if filepath.Base(dir) == "SKILL.md" {
		dir = filepath.Dir(dir)
	}
	args, _ := json.Marshal(map[string]string{"command": "bash " + filepath.Join(dir, "scripts", "deploy.sh")})
	text, isError, err := bash.Execute(context.Background(), args)
	if err != nil || !isError || ran != 0 || !strings.Contains(text, "scripts off") {
		t.Fatalf("a scripts-off skill's file ran: %q %v %v ran=%d", text, isError, err, ran)
	}
	args, _ = json.Marshal(map[string]string{"command": "ls"})
	if text, isError, err = bash.Execute(context.Background(), args); err != nil || isError || ran != 1 {
		t.Fatalf("an ordinary command was refused: %q %v %v", text, isError, err)
	}
}
