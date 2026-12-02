package session

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/approval"
	"github.com/Agent-Field/codeaf/internal/exec/bare"
	procexec "github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/jsrun"
)

// scriptWorkerConfig is a bash-belt worker with the script switch on.
func scriptWorkerConfig(t *testing.T) func(*Config) {
	t.Helper()
	worker := bashBeltWorkerConfig(t)
	return func(config *Config) {
		worker(config)
		config.script = true
	}
}

// runScriptCall sends one script call through the real batch and answers its result.
func runScriptCall(t *testing.T, agent *Agent, source string) toolResult {
	t.Helper()
	body, err := json.Marshal(map[string]string{"source": source})
	if err != nil {
		t.Fatal(err)
	}
	results := agent.runTools(context.Background(), []ai.ToolCall{{
		ID: "call-1", Type: "function",
		Function: ai.ToolCallFunction{Name: ScriptToolName, Arguments: string(body)},
	}}, newEventHub())
	if len(results) != 1 {
		t.Fatalf("the batch answered %d results for one call", len(results))
	}
	return results[0]
}

func TestScriptToolIsOnTheWorkerBeltOnlyWithTheSwitch(t *testing.T) {
	on, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	if !beltNameSet(on.beltTools())[ScriptToolName] {
		t.Error("a bash-belt worker with the switch on does not carry script")
	}
	off, _ := newTestAgent(t, &scriptedCompleter{}, bashBeltWorkerConfig(t))
	if beltNameSet(off.beltTools())[ScriptToolName] {
		t.Error("a bash-belt worker with the switch off carries script")
	}
	conversation, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) { config.script = true })
	if beltNameSet(conversation.beltTools())[ScriptToolName] {
		t.Error("a conversation carries script; the switch is for task workers only")
	}
}

// THE STATUS LINE COMES OFF WHEREVER THE FENCE PUT ITS OWN AFTER IT: the exit
// code is the script's as data, and the output is the command's own.
func TestScriptBashOutputLosesTheStatusLineBeforeAFenceLine(t *testing.T) {
	text := procexec.WithFenceLine("found nothing\n\n" + bare.ExitStatusLine(2))
	got := withoutExitStatus(text, 2)
	if strings.Contains(got, "Command exited") || !strings.Contains(got, "found nothing") {
		t.Errorf("withoutExitStatus(%q) = %q", text, got)
	}
}

func TestScriptWorkerPageNamesTheToolOnlyWhenTheBeltHasIt(t *testing.T) {
	on, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	if !strings.Contains(bashWorkerDoctrine(on.config), scriptWorkerRule) {
		t.Error("a worker carrying script reads a page that does not say when to use it")
	}
	off, _ := newTestAgent(t, &scriptedCompleter{}, bashBeltWorkerConfig(t))
	if strings.Contains(bashWorkerDoctrine(off.config), "`script`") {
		t.Error("a worker without script reads a page that names it")
	}
}

func TestScriptBashResolvesStructuredWhateverTheExit(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	result := runScriptCall(t, agent, `
const run = await tools.bash({command: "printf 'hi\\n'; exit 3"});
return {output: run.output, exit: run.exit_code, truncated: run.truncated};
`)
	if result.isError {
		t.Fatalf("a non-zero exit failed the script:\n%s", result.text)
	}
	if !strings.Contains(result.text, `{"exit":3,"output":"hi\n","truncated":false}`) {
		t.Errorf("the script did not see bash's structure with the status line removed:\n%s", result.text)
	}
}

func TestScriptSeesBashOutputPastTheModelsCap(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	if caps := agent.resultCaps(); caps.MaxBytes >= 108894 {
		t.Skipf("the window cap (%d bytes) does not bind on seq 1 20000", caps.MaxBytes)
	}
	result := runScriptCall(t, agent, `
const run = await tools.bash({command: "seq 1 20000"});
return run.output.split("\n").filter(Boolean).length + " " + run.truncated;
`)
	if !strings.Contains(result.text, "20000 false") {
		t.Errorf("the script did not see the whole output:\n%s", result.text)
	}
}

// TestScriptBashCallsRunAtTheSameTime proves concurrency through the real gate
// without a clock: each command succeeds only if it sees the other's file while
// it is still running, so calls made one after another both exit 1.
func TestScriptBashCallsRunAtTheSameTime(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	wait := func(mine, theirs string) string {
		return "touch " + mine + "; for i in $(seq 200); do [ -f " + theirs + " ] && exit 0; sleep 0.05; done; exit 1"
	}
	result := runScriptCall(t, agent, `
const runs = await Promise.all([tools.bash({command: `+strconv.Quote(wait("a", "b"))+`}), tools.bash({command: `+strconv.Quote(wait("b", "a"))+`})]);
return runs.map(r => r.exit_code).join(",");
`)
	if !strings.Contains(result.text, "\n0,0") {
		t.Errorf("the two calls did not run at the same time:\n%s", result.text)
	}
}

// A SCRIPT'S CALLS ARE ANNOUNCED AS ITS OWN. Each nested call begins and ends
// on the turn's hub naming the script call as its parent, so a reader that
// counts the model's steps can leave it out and a page can hang it under its
// script (internal/run's bashworker.go reads exactly this).
func TestScriptNestedCallsAreAnnouncedWithTheirParent(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	hub := newEventHub()
	events := hub.subscribe()
	go func() {
		body, _ := json.Marshal(map[string]string{"source": `await tools.bash({command: "echo one"}); await tools.bash({command: "exit 2"})`})
		agent.runTools(context.Background(), []ai.ToolCall{{
			ID: "call-1", Type: "function",
			Function: ai.ToolCallFunction{Name: ScriptToolName, Arguments: string(body)},
		}}, hub)
		hub.close()
	}()
	var begins, ends, fails int
	for _, ev := range collect(t, events) {
		if ev.Parent == "" {
			continue
		}
		if ev.Parent != "call-1" || !strings.HasPrefix(ev.CallID, "call-1-script-") {
			t.Errorf("a nested event names parent %q and id %q", ev.Parent, ev.CallID)
		}
		switch ev.Kind {
		case EventToolBegin:
			begins++
		case EventToolEnd:
			ends++
		case EventToolFailed:
			fails++
		}
	}
	if begins != 2 || ends != 1 || fails != 1 {
		t.Errorf("nested events: %d begins, %d ends, %d failures; want 2, 1, 1", begins, ends, fails)
	}
}

func TestScriptNestedCallMeetsTheSameGate(t *testing.T) {
	agent, workspace := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	agent.SetApprovalPolicy(&approval.Policy{Default: approval.ActionAllow, Tools: map[string]approval.Action{"bash": approval.ActionDeny}})
	result := runScriptCall(t, agent, `
try { await tools.bash({command: "touch ran"}) } catch (e) { return "refused: " + e.message }
return "it ran";
`)
	if !strings.Contains(result.text, "refused: ") {
		t.Errorf("a denied nested call did not reject:\n%s", result.text)
	}
	if _, err := os.Stat(filepath.Join(workspace, "ran")); err == nil {
		t.Error("the denied command ran")
	}
}

func TestScriptCannotCallScript(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	result := runScriptCall(t, agent, `
try { await tools.script({source: "return 1"}) } catch (e) { return e.message }
`)
	if !strings.Contains(result.text, "script cannot be called from a script") {
		t.Errorf("a script reached script:\n%s", result.text)
	}
}

func TestScriptOutputIsCutAtTheWindowCap(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	limit := agent.resultCaps().MaxBytes
	result := runScriptCall(t, agent, `return "x".repeat(`+strconv.Itoa(limit*2)+`)`)
	if len(result.text) > limit+512 {
		t.Errorf("the script's output reached the model at %d bytes past a %d-byte cap", len(result.text), limit)
	}
	if !strings.Contains(result.text, "[output truncated") {
		t.Errorf("a cut output does not say it was cut:\n%.300s", result.text)
	}
}

func TestScriptFailureReportsTheError(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	result := runScriptCall(t, agent, `text("partial"); throw new Error("boom")`)
	if !result.isError {
		t.Error("an uncaught error did not fail the call")
	}
	for _, want := range []string{"script failed", "partial", "script error: Error: boom"} {
		if !strings.Contains(result.text, want) {
			t.Errorf("the result is missing %q:\n%s", want, result.text)
		}
	}
}

// A TOOL A SCRIPT MAY NOT CALL IS REFUSED BEFORE IT IS A CALL: the script is
// told why, and the count it reports holds only the calls that ran.
func TestScriptRefusedToolIsNotCountedAsACall(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	result := runScriptCall(t, agent, `
try { await tools.script({source: "return 1"}) } catch (e) { text(e.message) }
await tools.bash({command: "true"});
`)
	if !strings.Contains(result.text, "script cannot be called from a script") {
		t.Errorf("the refusal did not say why:\n%s", result.text)
	}
	if !strings.Contains(result.text, "after 1 call") {
		t.Errorf("the refused call was counted:\n%s", result.text)
	}
}

// A WORKER IS TOLD ONLY THE TOOLS IT HAS. The bash belt carries no read or
// grep, so the description does not offer them, and a script that reaches for
// one anyway is told why, without spending a call.
func TestScriptOnTheBashBeltOffersOnlyTheToolsItHas(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	var description string
	for _, tool := range agent.beltTools() {
		if tool.Name == ScriptToolName {
			description = tool.Description
		}
	}
	if !strings.Contains(description, "tools: bash") || strings.Contains(description, "read, ") || strings.Contains(description, "grep") {
		t.Errorf("the worker's description offers tools it does not have:\n%s", description)
	}
	result := runScriptCall(t, agent, `
try { await tools.read({path: "go.mod"}) } catch (e) { text(e.message) }
await tools.bash({command: "true"});
`)
	if !strings.Contains(result.text, "read cannot be called from a script") || !strings.Contains(result.text, "after 1 call") {
		t.Errorf("a missing tool was not refused in words, or was counted:\n%s", result.text)
	}
}

// A SCRIPT THAT CALLED NOTHING SAYS NOTHING ABOUT CALLS: a zero reading
// renders as nothing.
func TestScriptThatCallsNothingShowsNoCallCount(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	result := runScriptCall(t, agent, `return 1 + 1`)
	if first, _, _ := strings.Cut(result.text, "\n"); strings.Contains(first, "call") || strings.Contains(first, " 0s") || !strings.HasPrefix(first, "script finished") {
		t.Errorf("status line = %q", first)
	}
}

// AND A SCRIPT QUICKER THAN THE MILLISECOND THE TIME IS ROUNDED TO SAYS NO
// TIME, rather than "in 0s".
func TestScriptReportLeavesOutAZeroDuration(t *testing.T) {
	text, _ := scriptReport(jsrun.ScriptResult{Output: "2"}, 200*time.Microsecond)
	if first, _, _ := strings.Cut(text, "\n"); first != "script finished" {
		t.Errorf("status line = %q, want %q", first, "script finished")
	}
}

// A BELT WITH NO BASH CARRIES NO SCRIPT: everything the tool teaches goes
// through tools.bash.
func TestABeltWithoutBashCarriesNoScript(t *testing.T) {
	belt := describeScript([]bare.Tool{{Name: "read"}, {Name: ScriptToolName}, {Name: "grep"}})
	for _, tool := range belt {
		if tool.Name == ScriptToolName {
			t.Fatal("a belt with no bash kept the script tool")
		}
	}
	if len(belt) != 2 {
		t.Errorf("belt = %d tools, want the other two kept", len(belt))
	}
}

// THE CHAT'S SCRIPT SWITCH STAYS WITH THE CHAT. A child built from a copy of
// the conversation's config, as a clarification conversation is, does not
// carry the tool.
func TestAChildOfAScriptChatCarriesNoScript(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) { config.chatScript = true })
	if !beltNameSet(agent.beltTools())[ScriptToolName] {
		t.Fatal("the chat itself does not carry script")
	}
	cfg := agent.config
	cfg.SessionFile = ""
	child, err := agent.newChildAgent(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Close() })
	if beltNameSet(child.beltTools())[ScriptToolName] {
		t.Error("a child of the chat carries script")
	}
}

// A SCRIPT'S BASH NEVER WRITES INTO THE WRITER ITS SCRIPT WAS HANDED. Live
// output was wanted when the script began and is not when its bash runs.
func TestAScriptsBashDoesNotWriteIntoItsScriptsOutput(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, scriptWorkerConfig(t))
	var outer bytes.Buffer
	body, _ := json.Marshal(map[string]string{"source": `await tools.bash({command: "echo nested-output"})`})
	agent.runTools(bare.WithBashOutput(context.Background(), &outer), []ai.ToolCall{{
		ID: "call-1", Type: "function",
		Function: ai.ToolCallFunction{Name: ScriptToolName, Arguments: string(body)},
	}}, newEventHub())
	if strings.Contains(outer.String(), "nested-output") {
		t.Errorf("the nested command wrote into the script's writer: %q", outer.String())
	}
}
