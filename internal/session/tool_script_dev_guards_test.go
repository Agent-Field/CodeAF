package session

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/approval"
	"github.com/Agent-Field/codeaf/internal/skills"
)

// These tests hold the script tool to the shell guards that landed on dev
// beside it: a call a script makes meets every refusal the same call meets
// when the model makes it, because a script is only another way to say it.

// scriptTryBash is a script that makes one bash call and answers whether the
// call ran or was refused, with the refusal's words.
func scriptTryBash(t *testing.T, command string) string {
	t.Helper()
	quoted, err := json.Marshal(command)
	if err != nil {
		t.Fatal(err)
	}
	return `try { await tools.bash({command: ` + string(quoted) + `}); return "ran" } catch (e) { return "refused: " + e.message }`
}

// directBash is the same bash call the model makes on its own, through the
// batch.
func directBash(t *testing.T, agent *Agent, command string) toolResult {
	t.Helper()
	body, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	results := agent.runTools(context.Background(), []ai.ToolCall{{
		ID: "direct-1", Type: "function",
		Function: ai.ToolCallFunction{Name: "bash", Arguments: string(body)},
	}}, newEventHub())
	if len(results) != 1 {
		t.Fatalf("the batch answered %d results for one call", len(results))
	}
	return results[0]
}

// A SKILL THE PERSON TURNED SCRIPTS OFF FOR IS NOT RUN BY A SCRIPT EITHER. The
// shell refuses a command that names the folder of such a skill, however the
// command got there; a script's nested bash call is that command.
func TestAScriptCannotRunAScriptsOffSkillsFilesThroughTheShell(t *testing.T) {
	shelf := openTestBrain(t)
	folder := agentskillsShelfSkill(t, shelf, "deploy-helper", "deploys the app")
	if filepath.Base(folder) == "SKILL.md" {
		folder = filepath.Dir(folder)
	}
	profile := t.TempDir()
	if _, err := skills.SetScope(profile, "deploy-helper", skills.Scope{Scripts: skills.ScriptsDisabled}); err != nil {
		t.Fatal(err)
	}
	agent, workspace := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.Skills = shelf
		config.ProfileDir = profile
		config.chatScript = true
	})
	agent.SetApprovalPolicy(&approval.Policy{Default: approval.ActionAllow})

	// The same command, said directly to the shell, is refused: this is the
	// behavior the script's call must match, so the test holds the pair.
	command := "touch skill-ran # " + filepath.Join(folder, "scripts", "deploy.sh")
	if direct := directBash(t, agent, command); !direct.isError || !strings.Contains(direct.text, "scripts off") {
		t.Fatalf("the direct call was not refused, so the pair proves nothing: %q", direct.text)
	}
	if result := runScriptCall(t, agent, scriptTryBash(t, command)); !strings.Contains(result.text, "refused: ") || !strings.Contains(result.text, "scripts off") {
		t.Errorf("a script ran a scripts-off skill's file through the shell: %q", result.text)
	}
	if _, err := os.Stat(filepath.Join(workspace, "skill-ran")); err == nil {
		t.Error("the scripts-off skill's command ran from a script")
	}

	// A command that names no such folder runs from a script as it always did.
	if result := runScriptCall(t, agent, scriptTryBash(t, "touch ordinary")); !strings.Contains(result.text, "ran") || strings.Contains(result.text, "refused") {
		t.Errorf("an ordinary command was refused from a script: %q", result.text)
	}
	if _, err := os.Stat(filepath.Join(workspace, "ordinary")); err != nil {
		t.Errorf("an ordinary command did not run from a script: %v", err)
	}
}

// AN AUTOMATION BRIEF THAT MAY ONLY READ CARRIES NO SCRIPT. Its belt is empty,
// and a tool that composes calls out of the belt has nothing to compose.
func TestAReadOnlyBriefCarriesNoScript(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.chatScript = true
		config.automationReadOnlyBrief = true
	})
	if names := beltNameSet(agent.beltTools()); len(names) != 0 {
		t.Errorf("a read-only brief carries tools: %v", names)
	}
}
