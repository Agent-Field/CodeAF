package exec

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	commandshell "github.com/Agent-Field/codeaf/internal/shell"
	"github.com/Agent-Field/codeaf/internal/store"
)

// A minimal-context leaf (Linear.WithMinimalContext) is `codeaf exec --blinders`.
// These tests run it on a scripted model in a temporary folder and read what the
// model was sent.

const minimalMarker = "MINIMAL-MARKER-91c2"

// minimalWorkspace holds the project's instruction files, a README and a source
// file, all carrying the marker, so anything that reads the project shows it.
func minimalWorkspace(t *testing.T) *Workspace {
	t.Helper()
	space := workspace(t)
	for name, body := range map[string]string{
		"AGENTS.md":  "Rules: " + minimalMarker + "\n",
		"CLAUDE.md":  "Rules: " + minimalMarker + "\n",
		"README.md":  "# Project\n\n" + minimalMarker + " is what this project does.\n",
		"main.go":    "package main\n\nfunc main() {}\n",
		"go.mod":     "module example.test/m\n\ngo 1.22\n",
		"notes.txt":  "the task names this file\n",
		"extra/x.go": "package extra\n",
	} {
		path := filepath.Join(space.Root(), filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return space
}

// firstRequestText is every word the model was sent on its first call.
func firstRequestText(t *testing.T, client *scriptedCompleter) (system, all string) {
	t.Helper()
	if len(client.seen) == 0 {
		t.Fatal("the scripted model was never asked")
	}
	var every []string
	for _, message := range client.seen[0] {
		var text strings.Builder
		for _, part := range message.Content {
			text.WriteString(part.Text)
		}
		if message.Role == "system" {
			system = text.String()
		}
		every = append(every, text.String())
	}
	return system, strings.Join(every, "\n---\n")
}

func TestMinimalContextLeafReadsTheNoteAndTheTaskAndNothingAboutTheProject(t *testing.T) {
	run := func(minimal bool) (system, all string) {
		client := &scriptedCompleter{}
		linear := NewLinear(client, minimalWorkspace(t), nil, 10, 1_000_000, time.Minute).WithMinimalContext(minimal)
		task := Task{NodeID: 1, Brief: "append a line to notes.txt", Contract: "Method: keep it short."}
		if _, err := linear.Run(context.Background(), task); err != nil {
			t.Fatalf("Run: %v", err)
		}
		return firstRequestText(t, client)
	}

	_, control := run(false)
	if !strings.Contains(control, "Repository orientation") || !strings.Contains(control, "AGENTS.md") {
		t.Fatalf("the ordinary leaf was not sent the project's orientation, so this test proves nothing:\n%.800s", control)
	}

	system, all := run(true)
	if strings.Contains(all, minimalMarker) {
		t.Errorf("a minimal-context leaf was sent project text:\n%s", all)
	}
	for _, absent := range []string{"Repository orientation", "AGENTS.md", "CLAUDE.md", "main.go", "extra/"} {
		if strings.Contains(all, absent) {
			t.Errorf("a minimal-context leaf was sent %q", absent)
		}
	}
	if !strings.Contains(system, MinimalContextNote) {
		t.Fatalf("the system message lacks the note:\n%s", system)
	}
	if !strings.Contains(all, "append a line to notes.txt") {
		t.Errorf("the task did not reach the model")
	}
	// A CALLER'S OWN WORKING METHOD COMES AFTER THE NOTE, in the system message.
	method := strings.Index(system, "Method: keep it short.")
	if method < 0 || method < strings.Index(system, MinimalContextNote) {
		t.Errorf("the caller's text (at %d) does not follow the note (at %d)", method, strings.Index(system, MinimalContextNote))
	}
	if strings.Count(all, "Method: keep it short.") != 1 {
		t.Errorf("the caller's text was sent %d times, want once", strings.Count(all, "Method: keep it short."))
	}
}

func TestMinimalContextLeafHoldsFiveToolsAndFetchesOnly(t *testing.T) {
	space := minimalWorkspace(t)
	brain, err := store.Open(filepath.Join(t.TempDir(), "brain.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = brain.Close() })

	// A store handed in, in either order, is not held.
	for _, linear := range []*Linear{
		NewLinear(&scriptedCompleter{}, space, nil, 10, 1_000_000, time.Minute).WithStore(brain).WithMinimalContext(true),
		NewLinear(&scriptedCompleter{}, space, nil, 10, 1_000_000, time.Minute).WithMinimalContext(true).WithStore(brain),
	} {
		if linear.history != nil || linear.media != nil {
			t.Fatalf("a minimal-context leaf holds a notebook or media: history=%v media=%v", linear.history, linear.media)
		}
	}

	tools := newToolbox(space, "1", NewWeb(), nil, nil, 0)
	tools.minimal = true
	var names []string
	var web map[string]any
	for _, definition := range tools.Definitions() {
		names = append(names, definition.Function.Name)
		if definition.Function.Name == "web" {
			web = definition.Function.Parameters
		}
	}
	want := []string{"edit", "job", "web", "write"}
	if _, err := commandshell.Bash(); err == nil {
		want = append(want, "sh")
	}
	slices.Sort(want)
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Fatalf("minimal tools = %v, want %v", names, want)
	}
	properties, _ := web["properties"].(map[string]any)
	if _, searches := properties["q"]; searches || properties["urls"] == nil {
		t.Errorf("web is not fetch-only: %v", web)
	}

	// A name outside the five is answered as an unknown name, and never run.
	result := tools.Execute(context.Background(), "recall", `{"terms":"x"}`)
	if !strings.Contains(result.Content, "no tool named") {
		t.Errorf("recall on a minimal-context toolbox answered %q", result.Content)
	}
	// And web with no urls does not search.
	result = tools.Execute(context.Background(), "web", `{"q":"anything"}`)
	if !strings.Contains(result.Content, "urls") {
		t.Errorf("web with only a query answered %q", result.Content)
	}

	// The ordinary toolbox still searches.
	ordinary := newToolbox(space, "1", nil, nil, nil, 0)
	for _, definition := range ordinary.Definitions() {
		if definition.Function.Name == "web" {
			if _, searches := definition.Function.Parameters["properties"].(map[string]any)["q"]; !searches {
				t.Errorf("the ordinary web tool lost its search argument")
			}
		}
	}
}
