package session

import (
	"context"
	"encoding/json"
	"errors"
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
	want := []string{"/tmp/codeaf1066", "/tmp/codeaf1066/internal", "/var/folders/xy/T/other"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("copies = %q, want %q", got, want)
	}
}

// A COPY IS LOST WHEN IT IS GONE OR HAS LOST ITS .git. The W8 clone was still a
// folder holding AGENTS.md and internal/, so "still there" is not "still a
// checkout". A folder inside a whole checkout is whole; one inside a lost copy
// is named by the outer copy only.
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
	got := lostCopies([]string{whole, filepath.Join(whole, "internal"), scraped, filepath.Join(scraped, "internal"), gone}, []string{root})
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
	if note, _ := agent.lostCopyNote(); note != "" {
		t.Fatalf("a conversation with no commands got a note: %s", note)
	}
	agent.mu.Lock()
	agent.messages = append(agent.messages, bashTurn("c1", "cd "+clone+" && git status"),
		ai.Message{Role: "tool", ToolCallID: "c1", Content: []ai.ContentPart{{Type: "text", Text: "On branch main"}}})
	agent.mu.Unlock()
	if note, _ := agent.lostCopyNote(); note != "" {
		t.Fatalf("a whole copy got a note: %s", note)
	}
}

// toolAnswer is the bash tool's answer to the call id.
func toolAnswer(id, text string) ai.Message {
	return ai.Message{Role: "tool", ToolCallID: id, Content: []ai.ContentPart{{Type: "text", Text: text}}}
}

// A FOLDER THAT NEVER WAS A CHECKOUT IS NOT A LOST ONE. `git status` in a
// plain temporary folder answers "not a git repository": the folder had no
// .git then, so its having none now is no loss and the turn says nothing.
func TestAGitCommandInAPlainTempFolderIsNotALostCopy(t *testing.T) {
	scratch, err := os.MkdirTemp(os.TempDir(), "w8-plain-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(scratch) })
	var seen []string
	completer := &scriptedCompleter{steps: []step{
		func(_ context.Context, messages []ai.Message) (*ai.Response, error) {
			seen = append(seen, userTextIn(messages[len(messages)-1:]))
			return textResponse("ok"), nil
		},
	}}
	agent, _ := newTestAgent(t, completer, nil)
	agent.mu.Lock()
	agent.messages = append(agent.messages,
		ai.Message{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "is this a repo?"}}},
		bashTurn("c1", "cd "+scratch+" && git status"),
		toolAnswer("c1", "fatal: not a git repository (or any of the parent directories): .git"),
		ai.Message{Role: "assistant", Content: []ai.ContentPart{{Type: "text", Text: "no"}}},
	)
	agent.mu.Unlock()
	collect(t, mustSubmit(t, agent, "ok, go on"))
	if len(seen) != 1 {
		t.Fatalf("the model was called %d times, want 1", len(seen))
	}
	if strings.Contains(seen[0], "no longer a git checkout") {
		t.Fatalf("a folder that never was a checkout was named lost:\n%s", seen[0])
	}
}

// A REFUSED TURN DOES NOT USE UP THE NOTE. A turn the spending limit refuses
// does no work, so the lost copy it would have named is named on the next turn
// that is accepted.
func TestARefusedTurnLeavesTheLostCopyNoteForTheNext(t *testing.T) {
	clone, err := os.MkdirTemp(os.TempDir(), "w8-refused-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(clone) })
	var seen []string
	completer := &scriptedCompleter{steps: []step{
		func(_ context.Context, messages []ai.Message) (*ai.Response, error) {
			seen = append(seen, userTextIn(messages[len(messages)-1:]))
			return textResponse("ok"), nil
		},
	}}
	agent, _ := newTestAgent(t, completer, nil)
	agent.mu.Lock()
	agent.messages = append(agent.messages,
		ai.Message{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "fix the bug"}}},
		bashTurn("c1", "cd "+clone+" && git log --oneline -3"),
		toolAnswer("c1", "abc fix"),
		ai.Message{Role: "assistant", Content: []ai.ContentPart{{Type: "text", Text: "pushed"}}},
	)
	agent.config.SpendRailUSD = 2
	agent.usage.CostUSD = 2.05
	agent.mu.Unlock()

	refused := collect(t, mustSubmit(t, agent, "what is the state of the task?"))
	if len(refused) != 1 || !errors.Is(refused[0].Err, ErrSpendRail) || len(seen) != 0 {
		t.Fatalf("the first turn = %v with %d model calls, want the limit's refusal", kinds(refused), len(seen))
	}
	agent.mu.Lock()
	agent.usage.CostUSD = 0
	agent.mu.Unlock()
	collect(t, mustSubmit(t, agent, "what is the state of the task?"))
	if len(seen) != 1 || !strings.Contains(seen[0], "no longer a git checkout") || !strings.Contains(seen[0], clone) {
		t.Fatalf("the accepted turn after the refusal does not name the lost copy: %q", seen)
	}
}

// A LOOK READS ONLY WHAT WAS ADDED. Each person's turn decodes the commands
// added since the last one, an assistant message whose commands have not
// answered yet is left for the next look (its answer says whether git found a
// checkout), and a history that was rewritten (compacted, rewound) is read
// again from its start.
func TestALostCopyLookReadsOnlyTheMessagesAddedSinceTheLast(t *testing.T) {
	roots := []string{"/tmp"}
	messages := []ai.Message{
		bashTurn("1", "cd /tmp/a && git status"), toolAnswer("1", "On branch main"),
		bashTurn("2", "cd /tmp/b && git log -1"), toolAnswer("2", "abc"),
	}
	var scan copyScan
	scan.read(messages, roots, false)
	if scan.parsed != 2 || strings.Join(scan.copies(), "|") != "/tmp/a|/tmp/b" {
		t.Fatalf("the first look decoded %d commands and found %q", scan.parsed, scan.copies())
	}
	scan.read(messages, roots, false)
	if scan.parsed != 2 {
		t.Fatalf("a look with nothing new decoded %d commands, want none more", scan.parsed-2)
	}

	// Its answer is not in yet: the command waits for the next look.
	messages = append(messages, bashTurn("3", "cd /tmp/plain && git status"))
	scan.read(messages, roots, false)
	if scan.parsed != 2 {
		t.Fatalf("an unanswered command was decoded: %d", scan.parsed)
	}
	messages = append(messages, toolAnswer("3", "fatal: not a git repository (or any of the parent directories): .git"),
		bashTurn("4", "cd /tmp/c && git status"), toolAnswer("4", "On branch main"))
	scan.read(messages, roots, false)
	if scan.parsed != 4 || strings.Join(scan.copies(), "|") != "/tmp/a|/tmp/b|/tmp/c" {
		t.Fatalf("the next look decoded %d commands and found %q", scan.parsed, scan.copies())
	}

	// Compacted: the history no longer holds what was read, so it is read
	// again from its start.
	rewritten := append([]ai.Message{{Role: "user", Content: []ai.ContentPart{{Type: "text", Text: "summary"}}}}, messages[6:]...)
	scan.read(rewritten, roots, false)
	if scan.parsed != 5 || strings.Join(scan.copies(), "|") != "/tmp/c" {
		t.Fatalf("after a rewrite the look decoded %d commands and found %q", scan.parsed, scan.copies())
	}
}

// THE CONVERSATION'S OWN CLEAN-UP IS NOT A LOSS. An agent that removes its
// clone when it is done (`rm -rf /tmp/x`, or `cd /tmp && rm -rf x`) is not told
// the copy was lost; one that clones it again afterwards and works there is
// watched again.
func TestACopyTheConversationRemovedItselfIsNotWatched(t *testing.T) {
	roots := []string{"/tmp"}
	messages := []ai.Message{
		bashTurn("1", "cd /tmp/done && git push"),
		bashTurn("2", "rm -rf /tmp/done"),
		bashTurn("3", "cd /tmp/tidy/internal && git status"),
		bashTurn("4", "cd /tmp && rm -rf tidy"),
		bashTurn("5", "cd /tmp/again && git status && cd /tmp && rm -rf again"),
		bashTurn("6", "git clone -q https://example.com/r.git /tmp/again && cd /tmp/again && git log -1"),
	}
	got := tempWorkingCopies(messages, roots)
	if strings.Join(got, "|") != "/tmp/again" {
		t.Fatalf("copies = %q, want only the copy worked in after its removal", got)
	}
}

// A CLONE ONE LEVEL DOWN IS WATCHED WHERE IT IS. `cd /tmp/work && git clone …
// repo && cd repo && git log` works in /tmp/work/repo; /tmp/work itself only
// held the clone, so it is never named as a lost checkout.
func TestACloneOneLevelDownIsWatchedWhereItIs(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.MkdirAll(filepath.Join(work, "repo", ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	messages := []ai.Message{
		bashTurn("1", "cd "+work+" && git clone --depth 1 https://example.com/r.git repo && cd repo && git log --oneline -1"),
		bashTurn("2", "git -C "+filepath.Join(work, "repo")+" status"),
	}
	copies := tempWorkingCopies(messages, []string{root})
	if strings.Join(copies, "|") != filepath.Join(work, "repo") {
		t.Fatalf("copies = %q, want only the clone itself", copies)
	}
	if lost := lostCopies(copies, []string{root}); len(lost) != 0 {
		t.Fatalf("a whole clone one level down was named lost: %q", lost)
	}
}
