package session

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"

	"github.com/Agent-Field/codeaf/internal/exec"
	"github.com/Agent-Field/codeaf/internal/search"
	"github.com/Agent-Field/codeaf/internal/store"
)

// A blinders run (minimal.go) opens on a page and a belt of its own and is told
// nothing about the project, the person or the other windows. These tests build
// everything in temporary folders and stores; none of them reaches a real home.

const blindersMarker = "ERRAND-MARKER-7f3a"

// blindersWorkspace is a folder whose two instruction files both carry the marker.
func blindersWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		text := "Project rule from " + name + ": " + blindersMarker + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestBlindersFlagPageCarriesNoInstructionFilesAndEndsOnTheNote(t *testing.T) {
	workspace := blindersWorkspace(t)
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	ordinary := renderSystemAt(Config{Workspace: workspace, Model: "test/model"}, now)
	if !strings.Contains(ordinary, blindersMarker) {
		t.Fatalf("the ordinary page lost the project's instruction files, so this test proves nothing:\n%s", ordinary)
	}

	blinders := renderSystemAt(Config{Workspace: workspace, Model: "test/model", MinimalContext: true}, now)
	if strings.Contains(blinders, blindersMarker) {
		t.Fatalf("a blinders run's page carries the project's instruction files:\n%s", blinders)
	}
	for _, absent := range []string{"# AGENTS.md", "# CLAUDE.md", "The project's own instructions"} {
		if strings.Contains(blinders, absent) {
			t.Errorf("a blinders run's page still says %q", absent)
		}
	}
	for _, kept := range []string{"You are codeaf", "# The answer", "# Messages from codeaf", "# Tools", "- Working directory: " + workspace} {
		if !strings.Contains(blinders, kept) {
			t.Errorf("a blinders run's page lost %q", kept)
		}
	}
	// THE NOTE STANDS WHERE THE PROJECT'S GUIDANCE WOULD HAVE, AFTER THE FACTS.
	if !strings.Contains(blinders, exec.MinimalContextNote) {
		t.Fatalf("a blinders run's page lacks the blinders note:\n%s", blinders)
	}
	if strings.Index(blinders, exec.MinimalContextNote) < strings.Index(blinders, "# Project") {
		t.Errorf("the blinders note comes before the project facts, not in the place of the project's guidance")
	}
	if strings.Contains(ordinary, exec.MinimalContextNote) {
		t.Errorf("the ordinary page carries the blinders note")
	}
}

func TestBlindersFlagPageNamesOnlyTheToolsItCarries(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	for _, fetcher := range []search.Fetcher{nil, blindersFetcher{}} {
		config := Config{Workspace: t.TempDir(), Model: "test/model", MinimalContext: true, SearchFetcher: fetcher}
		agent, _ := newTestAgent(t, &scriptedCompleter{}, func(c *Config) {
			*c = config
		})
		carried := beltNameSet(agent.beltTools())
		page := renderSystemAt(agent.config, now)
		for name := range namesIn(page) {
			if !toolUniverseWords[name] {
				continue
			}
			if !carried[name] {
				t.Errorf("a blinders run's page names `%s`, which is not on its belt %v", name, sortedToolNames(carried))
			}
		}
		for name := range carried {
			if !strings.Contains(page, "`"+name+"`") {
				t.Errorf("a blinders run carries `%s` and its page never says so", name)
			}
		}
	}
}

// toolUniverseWords is every tool name some other belt carries, which is what an
// blinders run's page must not spell unless its own belt has it.
var toolUniverseWords = map[string]bool{
	"read": true, "write": true, "edit": true, "bash": true, "jobs": true, "web_fetch": true,
	"grep": true, "find": true, "ls": true, "ask": true, "manual": true, "remember": true,
	"forget": true, "web_search": true, "propose_task": true, "tasks": true, "quick_task": true,
	"use_skill": true, "read_document": true, "automation": true, "watch": true,
	"search_conversations": true, "load_capability": true,
}

type blindersFetcher struct{}

func (blindersFetcher) Name() string { return "blinders-test" }

func (blindersFetcher) Fetch(context.Context, string) (string, error) { return "", nil }

func sortedToolNames(set map[string]bool) []string {
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func TestBlindersFlagBeltIsTheFileToolsAndShellAndNothingElse(t *testing.T) {
	// The fullest belt there is, with a brain and every machine wired in, then
	// narrowed: the allowlist must hold however much the conversation would have.
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.System = ""
		buildShippedConversation(t, config)
		config.MinimalContext = true
		config.SearchProvider = blindersSearcher{}
		config.SearchFetcher = blindersFetcher{}
	})
	names := sortedToolNames(beltNameSet(agent.beltTools()))
	want := []string{"bash", "edit", "jobs", "read", "web_fetch", "write"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("a blinders run's belt = %v, want %v", names, want)
	}
	for _, name := range names {
		for _, banned := range []string{"grep", "find", "ls", "search", "recall", "remember", "forget", "knowledge", "delegate", "skill", "task", "memory", "conversation"} {
			if name == banned || strings.Contains(name, banned) {
				t.Errorf("a blinders run carries %q, which looks like %q", name, banned)
			}
		}
	}
	if shelved := agent.shelvedNames(); len(shelved) != 0 {
		t.Errorf("a blinders run has a shelf of tools one call away: %v", shelved)
	}
	for _, tool := range agent.beltTools() {
		if tool.Name == "web_fetch" && strings.Contains(tool.Description, "web_search") {
			t.Errorf("web_fetch points at a tool the blinders does not carry: %s", tool.Description)
		}
	}
}

type blindersSearcher struct{}

func (blindersSearcher) Search(context.Context, string, int) ([]search.Result, error) {
	return nil, nil
}

func (blindersSearcher) Name() string { return "blinders-test" }

func TestBlindersFlagHasNoFetchToolWhereNoFetcherIsWired(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.MinimalContext = true
	})
	names := sortedToolNames(beltNameSet(agent.beltTools()))
	if got := strings.Join(names, ","); got != "bash,edit,jobs,read,write" {
		t.Fatalf("a blinders run with no fetcher carries %s", got)
	}
}

// TestBlindersFlagTurnReadsNoMemoryAndWritesNone is the whole of it at the wire: a
// turn on a scripted model, with a brain that holds a line and a workspace whose
// instruction files carry a marker. The control turn must see both; the blinders
// must see neither, and must leave the brain as it found it.
func TestBlindersFlagTurnReadsNoMemoryAndWritesNone(t *testing.T) {
	run := func(t *testing.T, minimal bool) (system string, requests int) {
		t.Helper()
		brain := openTestBrain(t)
		remember(t, brain, "marker line", "the person prefers "+blindersMarker)
		if _, err := brain.AddMemory(store.Memory{Owner: store.OwnerProject("alpha"), Text: "project " + blindersMarker}); err != nil {
			t.Fatal(err)
		}
		// The audit read includes all owners, even a new project created by the turn.
		before, err := brain.ListMemories(nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		completer := &scriptedCompleter{steps: []step{
			func(context.Context, []ai.Message) (*ai.Response, error) {
				return textResponse("done"), nil
			},
		}}
		agent, _ := newTestAgent(t, completer, func(config *Config) {
			config.System = ""
			config.Workspace = blindersWorkspace(t)
			config.Memory = brain
			config.MemoryIndex = brain
			config.MemoryProjectKey = "alpha"
			config.ProfileDir = t.TempDir()
			writeProfileRow(t, config.ProfileDir, "memory.enabled", "on")
			config.MinimalContext = minimal
		})
		events, err := agent.Submit(context.Background(), "please remember that I like tabs, and write the file")
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		collect(t, events)
		settleMemory(agent)
		request := completer.request(0)
		if len(request) == 0 {
			t.Fatal("the scripted model was never asked")
		}
		again, err := brain.ListMemories(nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(again, before) {
			t.Errorf("the turn changed memory records: before %+v, after %+v", before, again)
		}
		return messageText(request[0]), completer.requests()
	}

	control, _ := run(t, false)
	if !strings.Contains(control, "<memory>") || !strings.Contains(control, "the person prefers "+blindersMarker) || !strings.Contains(control, "project "+blindersMarker) {
		t.Fatalf("the ordinary turn did not carry both stored lines, so this test proves nothing:\n%.600s", control)
	}
	blinders, requests := run(t, true)
	if strings.Contains(blinders, blindersMarker) || strings.Contains(blinders, "<memory>") {
		t.Fatalf("a blinders run's first request carries memory or the project's instructions:\n%s", blinders)
	}
	if requests != 1 {
		t.Errorf("a blinders run's one turn made %d model calls, want 1", requests)
	}
}

func TestBlindersFlagAsksNoModelForASecondOpinion(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.MinimalContext = true
		config.AskConsent = true
		config.Unattended = true
		config.Budget = Budget{Wall: time.Hour}
	})
	ctx := context.Background()
	user := userText("please build me a very large and thorough thing across the whole project, step by step")
	if agent.checkpoints(ctx, user) {
		t.Error("a blinders run reads its own turn: checkpoints are on")
	}
	if race := agent.routeAhead(ctx, user); race != nil {
		t.Error("a blinders run's turn was routed")
	}
	if race := agent.judgeAhead(ctx, user, false, "an answer"); race != nil {
		t.Error("a blinders run's answer was judged after the turn")
	}
	if _, ok := agent.principal.(*Person); !ok {
		t.Errorf("a blinders run has a goal owner of type %T, want the person", agent.principal)
	}
	if text := agent.volatileBlockLocked(); text != "" {
		t.Errorf("a blinders run is told about other windows or a card: %q", text)
	}
	if agent.tellsElsewhere() {
		t.Error("a blinders run reads the other windows' work")
	}
}

func TestBlindersFlagConfigHasNoSeamsLeftToReadFrom(t *testing.T) {
	config := Config{
		MinimalContext:     true,
		Memory:             openTestBrain(t),
		MemoryIndex:        openTestBrain(t),
		Skills:             openTestBrain(t),
		MemoryImport:       "legacy",
		QuickTasks:         true,
		Divide:             true,
		IntentNames:        true,
		DeterministicNames: false,
	}
	config.applyMinimalContext()
	if config.Memory != nil || config.MemoryIndex != nil || config.Skills != nil || config.MemoryImport != "" {
		t.Errorf("the brain, the index, the shelf or the import survived: %+v", config)
	}
	if config.QuickTasks || config.Divide || config.IntentNames || !config.DeterministicNames {
		t.Errorf("a hand-out or a model-written name survived: quick=%v divide=%v intent=%v deterministic=%v",
			config.QuickTasks, config.Divide, config.IntentNames, config.DeterministicNames)
	}
	ordinary := Config{Memory: openTestBrain(t)}
	ordinary.applyMinimalContext()
	if ordinary.Memory == nil {
		t.Error("an ordinary config lost its brain")
	}
}
