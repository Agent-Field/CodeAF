package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/approval"
	"github.com/Agent-Field/codeaf/internal/exec"
)

// A SAVED PROGRAM'S SCRIPT STAYS INSIDE WHAT ITS PROGRAM DECLARED. A program
// whose manifest names only `script` may not read a file by calling `read`
// itself, and it may not do it by having its script call `read` either; a
// program that declares `read` too may do both. The approval policy allows
// everything here, so the manifest is the only thing in the way.
func TestASavedProgramsScriptKeepsTheToolsItDeclared(t *testing.T) {
	agent, workspace := newTestAgent(t, &scriptedCompleter{}, chatScriptConfig)
	agent.SetApprovalPolicy(&approval.Policy{Default: approval.ActionAllow})
	if err := os.WriteFile(filepath.Join(workspace, "fixture.txt"), []byte("fixture contents"), 0o644); err != nil {
		t.Fatal(err)
	}
	program := func(declared ...string) *subharnessEnv {
		env := &subharnessEnv{
			agent: agent, ep: agent.newEpisode(), hub: newEventHub(),
			manifest: exec.Manifest{Whitelist: declared},
		}
		t.Cleanup(env.close)
		return env
	}
	source := `try { return await tools.read({path: "fixture.txt"}) } catch (e) { return "refused: " + e.message }`

	only := program(ScriptToolName)
	if _, err := only.Tool(t.Context(), "read", map[string]any{"path": "fixture.txt"}); err == nil || !strings.Contains(err.Error(), "declared it uses") {
		t.Fatalf("the direct call was not refused by the manifest, so the pair proves nothing: %v", err)
	}
	got, err := only.Tool(t.Context(), ScriptToolName, map[string]any{"source": source})
	if err != nil {
		t.Fatalf("the script call failed: %v", err)
	}
	if strings.Contains(got.Text, "fixture contents") || !strings.Contains(got.Text, "refused: read is not one of the tools this program declared it uses") {
		t.Errorf("a script reached a tool its program did not declare: %q", got.Text)
	}

	both := program(ScriptToolName, "read")
	got, err = both.Tool(t.Context(), ScriptToolName, map[string]any{"source": source})
	if err != nil || !strings.Contains(got.Text, "fixture contents") {
		t.Errorf("a script was refused a tool its program declared: %q, %v", got.Text, err)
	}
}
