package session

// AN APP CONVERSATION KEPT OFF THIS COMPUTER HAS NO HAND ON IT.
//
// The shape the walkthrough of 2026-12-20 needed: an Afi conversation asked to
// review a project's document ran `find` over the home folder and set off
// macOS's privacy prompts. These tests build the fullest door there is (every
// machine, memory, accounts, the web pair) and mark it [Config.AppToolsOnly],
// so a family that leaks back onto the belt fails here by name.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/exec/bare"
)

func buildAppToolsOnlyConversation(t *testing.T, config *Config) {
	buildShippedConversation(t, config)
	config.SearchProvider = &scriptedSearch{}
	config.SearchFetcher = &scriptedFetch{}
	config.ClientTools = clientToolsFixture()
	config.AppToolsOnly = true
}

func TestAnAppToolsOnlyConversationCarriesTheAppsToolsAndNoOther(t *testing.T) {
	stateHome := filepath.Join(t.TempDir(), "codeaf-home")
	agent, workspace := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.System = ""
		config.StateHome = stateHome
		buildAppToolsOnlyConversation(t, config)
	})
	var names []string
	for _, tool := range agent.beltTools() {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "app_note" {
		t.Fatalf("the belt is %v, want the app's own tool alone", names)
	}
	if shelved := agent.shelvedTools(); len(shelved) != 0 {
		t.Fatalf("%d tools wait on a shelf a loader could reach: %v", len(shelved), shelved[0].Name)
	}
	if got := len(agent.beltDefinitions()); got != 1 {
		t.Fatalf("the request would carry %d tool definitions, want 1", got)
	}

	page := renderSystemAt(agent.config, time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC))
	// The page is wrapped at a fixed width; the sentences are read across it.
	words := strings.Join(strings.Fields(page), " ")
	for _, want := range []string{
		"You have no access to this computer",
		"Never look for anything on this computer",
		"only when they attach it to a message",
		"## Tools from the app: notes Use the app's notes.",
		"- Now: 2026-12-20 18:00",
	} {
		if !strings.Contains(words, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	// The folders that pointed the model at the disk are not named at all.
	for _, absent := range []string{workspace, stateHome, "Working directory", "`bash`", "`read`", "`glob`", "web_fetch"} {
		if strings.Contains(page, absent) {
			t.Errorf("the page names %q", absent)
		}
	}
}

// A model that calls an engine tool anyway is answered that it has none, and
// nothing runs: the marker the command would have made is never made.
func TestAnAppToolsOnlyConversationRunsNoCommandItWasNotGiven(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	completer := &scriptedCompleter{steps: []step{
		func(context.Context, []ai.Message) (*ai.Response, error) {
			return toolResponse("call-1", "bash", `{"command":"touch `+marker+`"}`), nil
		},
		func(context.Context, []ai.Message) (*ai.Response, error) {
			return textResponse("I can't reach this computer here."), nil
		},
	}}
	agent, _ := newTestAgent(t, completer, func(config *Config) { buildAppToolsOnlyConversation(t, config) })
	collect(t, mustSubmit(t, agent, "find the recommendation document on my disk"))
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a conversation kept off this computer ran a command on it")
	}
	if got := roleText(completer.request(1), "tool"); !strings.Contains(got, "Unknown tool") {
		t.Fatalf("the refused call answered %q, want it named as a tool this conversation does not have", got)
	}
}

// The same door without the mark keeps its whole belt: the mark is the one
// thing that takes the computer away.
func TestTheSameDoorWithoutTheMarkKeepsItsComputer(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		buildAppToolsOnlyConversation(t, config)
		config.AppToolsOnly = false
	})
	held := beltNameSet(agent.beltTools())
	for _, name := range []string{"bash", "read", "app_note"} {
		if !held[name] {
			t.Errorf("an ordinary app conversation lost %s", name)
		}
	}
}

// THE DOORS THAT ARM A FAMILY LATER STAY SHUT TOO. The belt is composed once,
// but an account connected from the surface, a folder's furrow verbs, a loaded
// group or a workstream's clock verb arrive afterwards through armFamily. Of
// those, a conversation kept off this computer takes its team verbs alone,
// which direct a crew and reach nothing here; and the note an account leaves
// says nothing arrived, because nothing did.
func TestAnAppToolsOnlyConversationArmsNothingLaterButTeamVerbs(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.connectHub = &fakeHub{}
		config.BaseURL = "http://localhost/v1"
		config.ClientTools = clientToolsFixture()
		config.AppToolsOnly = true
	})

	agent.NoteConnected("google", "you@example.test")
	if hasTool(agent, "calendar_list") {
		t.Fatalf("an account connected from the surface armed its family: %v", beltNames(agent))
	}
	agent.mu.Lock()
	var note string
	if len(agent.steering) == 1 {
		note = agent.steering[0].text()
	}
	agent.mu.Unlock()
	if !strings.Contains(note, "nothing it can be used for") {
		t.Fatalf("the note promises tools that never arrived: %q", note)
	}

	object := json.RawMessage(`{"type":"object","properties":{}}`)
	armed, err := agent.armFamily([]bare.Tool{
		{Name: "bash", Description: "Run a command.", Schema: object},
		{Name: teamStatusToolName, Description: teamStatusDescription, Schema: json.RawMessage(teamStatusSchema)},
		{Name: "read", Description: "Read a file.", Schema: object},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(armed, []string{teamStatusToolName}) {
		t.Fatalf("armed %v, want the team verb alone", armed)
	}
	if hasTool(agent, "bash") || hasTool(agent, "read") || !hasTool(agent, teamStatusToolName) {
		t.Fatalf("the belt after arming: %v", beltNames(agent))
	}
}
