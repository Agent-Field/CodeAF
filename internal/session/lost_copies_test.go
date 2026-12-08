package session

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

// bashTurn is an assistant turn that ran command through the bash tool, the
// shape the journal reloads into the conversation.
func bashTurn(id, command string) ai.Message {
	args, _ := json.Marshal(map[string]string{"command": command})
	return ai.Message{Role: "assistant", ToolCalls: []ai.ToolCall{{ID: id, Type: "function",
		Function: ai.ToolCallFunction{Name: "bash", Arguments: string(args)}}}}
}

// THE COPIES ARE READ FROM THE CONVERSATION'S OWN COMMANDS, the way the W8 run
// spelled them: a clone made by `cd /tmp && git clone … name; cd name`, then
// every later command `cd /tmp/name && git …`. A folder only read from, a folder
// outside a temporary root and a non-git command are not checkouts.
func TestTempWorkingCopiesAreTheTempFoldersUsedAsGitCheckouts(t *testing.T) {
	roots := []string{"/tmp", "/private/tmp", "/var/folders/xy/T"}
	messages := []ai.Message{
		bashTurn("1", "cd /tmp && rm -rf codeaf1066 && git clone --quiet https://github.com/Agent-Field/CodeAF.git codeaf1066; cd codeaf1066 && git log --oneline -3"),
		bashTurn("2", "cd /tmp/codeaf1066 && git add docs && git commit -q -m x && git push"),
		bashTurn("3", "cd \"/tmp/codeaf1066/internal\" && git diff --stat"),
		bashTurn("4", "cat /tmp/notes.txt && ls /tmp/readonly"),
		bashTurn("5", "cd /tmp/scratch-build && make"),
		bashTurn("6", "git -C /var/folders/xy/T/other status"),
		bashTurn("7", "cd /Users/someone/Code/CodeAF && git status"),
		{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "cd /tmp/said-by-person && git log"}}},
	}
	got := tempWorkingCopies(messages, roots)
	want := []string{"/tmp/codeaf1066", "/var/folders/xy/T/other"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("copies = %q, want %q", got, want)
	}
}

// A COPY IS LOST WHEN IT IS GONE OR HAS LOST ITS .git. The W8 clone was still a
// folder holding AGENTS.md and internal/, so "still there" is not "still a
// checkout".
func TestLostCopiesAreTheOnesWithoutAGitFolder(t *testing.T) {
	root := t.TempDir()
	whole := filepath.Join(root, "whole")
	scraped := filepath.Join(root, "scraped")
	gone := filepath.Join(root, "gone")
	for _, dir := range []string{filepath.Join(whole, ".git"), filepath.Join(scraped, "internal")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(scraped, "AGENTS.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := lostCopies([]string{whole, scraped, gone})
	if strings.Join(got, "|") != scraped+"|"+gone {
		t.Fatalf("lost = %q, want the scraped and the gone copy", got)
	}
}

// THE TURN OPENS ON THE LOST COPY, ONCE. A conversation that cloned into a
// temporary folder and comes back to find it cleared is told before its turn
// works, with where to make a fresh copy, and is not told again on the next
// turn of the same process.
func TestATurnOpensOnALostTempWorkingCopyOnce(t *testing.T) {
	clone, err := os.MkdirTemp(os.TempDir(), "w8-clone-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(clone) })
	// What the OS clean-up left: a file it had not reached, and no .git.
	if err := os.WriteFile(filepath.Join(clone, "AGENTS.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var seen []string
	completer := &scriptedCompleter{steps: []step{
		func(_ context.Context, messages []ai.Message) (*ai.Response, error) {
			seen = append(seen, userTextIn(messages[len(messages)-1:]))
			return textResponse("ok"), nil
		},
		func(_ context.Context, messages []ai.Message) (*ai.Response, error) {
			seen = append(seen, userTextIn(messages[len(messages)-1:]))
			return textResponse("ok"), nil
		},
	}}
	agent, workspace := newTestAgent(t, completer, nil)
	agent.mu.Lock()
	agent.messages = append(agent.messages,
		ai.Message{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "fix the bug"}}},
		bashTurn("c1", "cd "+clone+" && git log --oneline -3"),
		ai.Message{Role: "tool", ToolCallID: "c1", Content: []ai.ContentPart{{Type: "text", Text: "abc fix"}}},
		ai.Message{Role: "assistant", Content: []ai.ContentPart{{Type: "text", Text: "pushed"}}},
	)
	agent.mu.Unlock()

	collect(t, mustSubmit(t, agent, "what is the state of the task?"))
	if len(seen) != 1 {
		t.Fatalf("the model was called %d times, want 1", len(seen))
	}
	first := seen[0]
	if !strings.Contains(first, "what is the state of the task?") {
		t.Fatalf("the person's words are missing from the turn:\n%s", first)
	}
	for _, want := range []string{"no longer a git checkout", clone, "temporary folder", "operating system clears", workspace} {
		if !strings.Contains(first, want) {
			t.Fatalf("the turn does not say %q:\n%s", want, first)
		}
	}

	collect(t, mustSubmit(t, agent, "and now?"))
	if len(seen) != 2 {
		t.Fatalf("the model was called %d times, want 2", len(seen))
	}
	if strings.Contains(seen[1], "no longer a git checkout") {
		t.Fatalf("the lost copy was named again on the next turn:\n%s", seen[1])
	}
}

// A WHOLE COPY SAYS NOTHING, and neither does a conversation that never used a
// temporary folder: the note costs nothing on every other turn.
func TestAWholeTempCopySaysNothing(t *testing.T) {
	clone, err := os.MkdirTemp(os.TempDir(), "w8-whole-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(clone) })
	if err := os.MkdirAll(filepath.Join(clone, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	agent, _ := newTestAgent(t, &scriptedCompleter{}, nil)
	if note := agent.lostCopyNote(); note != "" {
		t.Fatalf("a conversation with no commands got a note: %s", note)
	}
	agent.mu.Lock()
	agent.messages = append(agent.messages, bashTurn("c1", "cd "+clone+" && git status"))
	agent.mu.Unlock()
	if note := agent.lostCopyNote(); note != "" {
		t.Fatalf("a whole copy got a note: %s", note)
	}
}
