package session

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// A step is said in the words a person uses, in the tense of where it is.
func TestToolStepWordsSayAStepAsAPersonWould(t *testing.T) {
	for _, c := range []struct {
		tool, connector string
		want            StepWords
	}{
		{"gmail_search", "Google", StepWords{Running: "Checking Gmail", Done: "Checked Gmail", Failed: "Couldn't check Gmail"}},
		{"ws_order_create", "", StepWords{Running: "Drafting an automation", Done: "Drafted an automation", Failed: "Couldn't draft an automation"}},
		{"ws_project_create", "", StepWords{Running: "Creating a project", Done: "Created a project", Failed: "Couldn't create a project"}},
		{"propose_task", "", StepWords{Running: "Drafting a task", Done: "Drafted a task", Failed: "Couldn't draft a task"}},
		{"bash", "", StepWords{Running: "Running a command", Done: "Ran a command", Failed: "Couldn't run a command"}},
		// A connector's own tool, which no table could know in advance, is said
		// by the connector's display name.
		{"notion_search_pages", "Notion", StepWords{Running: "Checking Notion", Done: "Checked Notion", Failed: "Couldn't check Notion"}},
		{"use_service", "Linear", StepWords{Running: "Checking Linear", Done: "Checked Linear", Failed: "Couldn't check Linear"}},
		// A tool nobody wrote words for never shows its id.
		{"frobnicate_v2", "", StepWords{Running: "Working on a step", Done: "Finished a step", Failed: "A step didn't finish"}},
	} {
		if got := ToolStepWords(c.tool, c.connector); got != c.want {
			t.Errorf("ToolStepWords(%q, %q) = %+v, want %+v", c.tool, c.connector, got, c.want)
		}
	}
}

// LAW: EVERY TOOL AFI OR A SESSION CAN CALL HAS ITS OWN WORDS. A tool added
// to a belt without a row in stepPhrases would be said by the generic
// fallback, which is honest but tells a person nothing; this keeps the table
// whole. The tools are every belt this package arms (agentToolUniverse) and
// every tool name spelled in its source or the bare belt's.
func TestLawEveryToolHasItsOwnStepWords(t *testing.T) {
	names := map[string]bool{}
	for _, name := range agentToolUniverse(t) {
		names[name] = true
	}
	for _, name := range spelledToolNames(t, ".", filepath.Join("..", "exec", "bare")) {
		names[name] = true
	}
	var missing []string
	for name := range names {
		if notATool[name] {
			continue
		}
		if _, ok := stepPhrases[name]; !ok {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("tools with no step words in stepPhrases (steplabel.go): %s", strings.Join(missing, ", "))
	}
	for name, phrase := range stepPhrases {
		words := ToolStepWords(name, "")
		for _, line := range []string{words.Running, words.Done, words.Failed} {
			if strings.Contains(line, "_") || strings.Contains(strings.ToLower(line), "workspace") || strings.Contains(strings.ToLower(line), "agent") {
				t.Errorf("%s says %q: no tool ids, no \"workspace\", no \"agent\"", name, line)
			}
		}
		if phrase.object == "" {
			t.Errorf("%s has no object", name)
		}
	}
}

// notATool are strings the source scan finds in a tool-shaped spelling that
// name something else.
var notATool = map[string]bool{
	"answer": true, // a JSON schema's name (errand.go)
}

var toolSpelling = regexp.MustCompile(`(?:\bName:\s+|Tool(?:Name)?\s*=\s*)"([a-z][a-z0-9_]*)"`)

func spelledToolNames(t *testing.T, dirs ...string) []string {
	t.Helper()
	var out []string
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range toolSpelling.FindAllStringSubmatch(string(raw), -1) {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// ws_remind says what it sets up: a call with a look is a watch.
func TestToolCallStepWordsSayAWatchAsAWatch(t *testing.T) {
	for _, c := range []struct {
		args string
		want StepWords
	}{
		{`{"say":"call the venue","when":{"in":"2h"}}`, StepWords{Running: "Setting up a reminder", Done: "Set up a reminder", Failed: "Couldn't set up a reminder"}},
		{`{"say":"they replied","when":{"every":"1h"},"look":{"command":"ls","condition":"a file arrived"}}`, StepWords{Running: "Setting up a watch", Done: "Set up a watch", Failed: "Couldn't set up a watch"}},
		{`{"say":"x","look":null}`, StepWords{Running: "Setting up a reminder", Done: "Set up a reminder", Failed: "Couldn't set up a reminder"}},
		{`not json`, StepWords{Running: "Setting up a reminder", Done: "Set up a reminder", Failed: "Couldn't set up a reminder"}},
	} {
		if got := ToolCallStepWords("ws_remind", "", c.args); got != c.want {
			t.Errorf("ToolCallStepWords(ws_remind, %s) = %+v, want %+v", c.args, got, c.want)
		}
	}
	if got, want := ToolCallStepWords("bash", "", `{"look":{}}`), ToolStepWords("bash", ""); got != want {
		t.Errorf("another tool's words changed: %+v, want %+v", got, want)
	}
}
