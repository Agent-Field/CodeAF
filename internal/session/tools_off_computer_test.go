package session

// THE HOME AFI KEEPS ITS ACCOUNTS, THE WEB AND MEMORY, AND LOSES THIS COMPUTER.
//
// The owner's decision of 2026-12-20 (tools_off_computer.go). These tests build
// the fullest door there is, as tools_app_only_test.go does, and mark it
// [Config.OffComputer]: a family that leaks back onto the belt, a door that
// starts work here, or a page that names a folder fails by name.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/exec/bare"
	"github.com/Agent-Field/codeaf/internal/store"
)

func buildOffComputerConversation(t *testing.T, config *Config) {
	buildShippedConversation(t, config)
	config.SearchProvider = &scriptedSearch{}
	config.SearchFetcher = &scriptedFetch{}
	config.ClientTools = clientToolsFixture()
	config.OffComputer = true
}

// computerHands is every tool of the full belt that reaches this computer or
// starts work on it. None may ride an off-computer belt or wait on its shelf.
var computerHands = []string{
	"bash", "read", "write", "edit", "find", "grep", "glob", "ls", "jobs", "watch",
	"read_document", "share_deliverable", "use_skill", "load_capability", "automation",
	"propose_task", "quick_task", "tasks", "build_harness", "list_harnesses", "settings", "change_setting",
}

func TestAnOffComputerConversationCarriesItsAccountsTheWebAndMemoryAndNoComputer(t *testing.T) {
	stateHome := filepath.Join(t.TempDir(), "codeaf-home")
	agent, workspace := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.System = ""
		config.StateHome = stateHome
		buildOffComputerConversation(t, config)
	})
	var names []string
	for _, tool := range agent.beltTools() {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	// The allowlist, whole: the app's tool, `ask`, the memory hands, the web
	// pair and the accounts pair.
	want := []string{"app_note", "ask", "forget", "remember", "search_conversations", "search_memories", "services", "use_service", "web_fetch", "web_search"}
	if !slices.Equal(names, want) {
		t.Fatalf("the belt is %v, want %v", names, want)
	}
	held := beltNameSet(agent.beltTools())
	for _, hand := range computerHands {
		if held[hand] {
			t.Errorf("the belt carries %s", hand)
		}
	}
	if shelved := agent.shelvedTools(); len(shelved) != 0 {
		t.Fatalf("%d tools wait on a shelf a loader could reach: %v", len(shelved), shelved[0].Name)
	}

	page := renderSystemAt(agent.config, time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC))
	words := strings.Join(strings.Fields(page), " ")
	for _, said := range []string{
		"You have no access to this computer: no shell, no files, no folders and no programs",
		"Never look for anything on this computer",
		"Through your tools you reach the app's own tools, listed at the end of this page, the person's connected accounts, such as their mail and calendar, the web and what is kept in memory, and nothing else.",
		"only when they attach it to a message: its words are then in that message",
		"Every agent you start, a crew member included, is kept off this computer too.",
		"## Tools from the app: notes Use the app's notes.",
		"- Now: 2026-12-20 18:00",
	} {
		if !strings.Contains(words, said) {
			t.Errorf("the page does not say %q", said)
		}
	}
	for _, absent := range []string{workspace, stateHome, "Working directory", "Workstation", "Shell:", "`bash`", "`read`", "`glob`", "data folder"} {
		if strings.Contains(page, absent) {
			t.Errorf("the page names %q", absent)
		}
	}
}

// The page promises no family the belt lacks: without the web, the accounts or
// memory, it does not name them.
func TestAnOffComputerPageNamesOnlyTheFamiliesItCarries(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.System = ""
		config.OffComputer = true
	})
	if names := beltNames(agent); !slices.Equal(names, []string{"ask"}) {
		t.Fatalf("a bare off-computer door carries %v, want ask alone", names)
	}
	page := renderSystemAt(agent.config, time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC))
	for _, absent := range []string{"Through your tools", "the web", "connected accounts", "kept in memory"} {
		if strings.Contains(page, absent) {
			t.Errorf("a door with none of the families says %q", absent)
		}
	}
	if !strings.Contains(page, "You have no access to this computer") {
		t.Fatal("the page does not say it cannot reach this computer")
	}
}

// A model that calls a computer tool anyway is answered that it has none, and
// nothing runs.
func TestAnOffComputerConversationRunsNoCommand(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	completer := &scriptedCompleter{steps: []step{
		func(context.Context, []ai.Message) (*ai.Response, error) {
			return toolResponse("call-1", "bash", `{"command":"touch `+marker+`"}`), nil
		},
		func(context.Context, []ai.Message) (*ai.Response, error) {
			return textResponse("I can't reach this computer here."), nil
		},
	}}
	agent, _ := newTestAgent(t, completer, func(config *Config) { buildOffComputerConversation(t, config) })
	collect(t, mustSubmit(t, agent, "run the tests in my project"))
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a conversation kept off this computer ran a command on it")
	}
	if got := roleText(completer.request(1), "tool"); !strings.Contains(got, "Unknown tool") {
		t.Fatalf("the refused call answered %q, want it named as a tool this conversation does not have", got)
	}
}

// AN ACCOUNT CONNECTED LATER ARMS ITS FAMILY, AND A TEAM VERB ARRIVES WHEN IT
// MANAGES A CREW, but nothing else a later door offers: a shell, a file hand
// or a folder's verbs are dropped at armFamily.
func TestAnOffComputerConversationArmsItsAccountsAndTeamVerbsAndNothingElse(t *testing.T) {
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.connectHub = &fakeHub{}
		config.BaseURL = "http://localhost/v1"
		config.OffComputer = true
	})
	agent.NoteConnected("google", "you@example.test")
	for _, name := range []string{"gmail_search", "gmail_read", "calendar_list"} {
		if !hasTool(agent, name) {
			t.Errorf("the connected account's %s did not arrive: %v", name, beltNames(agent))
		}
	}
	agent.mu.Lock()
	var note string
	if len(agent.steering) == 1 {
		note = agent.steering[0].text()
	}
	agent.mu.Unlock()
	if strings.Contains(note, "nothing it can be used for") {
		t.Fatalf("the note says nothing arrived when the family did: %q", note)
	}

	object := json.RawMessage(`{"type":"object","properties":{}}`)
	armed, err := agent.armFamily([]bare.Tool{
		{Name: "bash", Description: "Run a command.", Schema: object},
		{Name: teamStatusToolName, Description: teamStatusDescription, Schema: json.RawMessage(teamStatusSchema)},
		{Name: "read", Description: "Read a file.", Schema: object},
		{Name: "furrow_plant", Description: "Plant a furrow.", Schema: object},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(armed, []string{teamStatusToolName}) {
		t.Fatalf("armed %v, want the team verb alone", armed)
	}
	for _, name := range []string{"bash", "read", "furrow_plant"} {
		if hasTool(agent, name) {
			t.Errorf("%s was armed: %v", name, beltNames(agent))
		}
	}
}

// AN ACCOUNT THAT RUNS AS A PROGRAM ON THIS COMPUTER (a custom MCP server
// started from a command) is never asked what it brings, because asking starts
// it: it is left out of the list and refused by name. The same account reached
// at an address is asked as before.
func TestAnOffComputerConversationNeverStartsALocalAccount(t *testing.T) {
	hub := servedHub(servedList())
	hub.servedLocal = true
	completer := &scriptedCompleter{steps: useServiceTurn("notion")}
	agent, _ := newTestAgent(t, completer, func(config *Config) {
		config.connectHub = hub
		config.BaseURL = "http://localhost/v1"
		config.AskConsent = true
		config.OffComputer = true
	})
	if listed := renderServices(agent.reachableServices(), "", agent.connectedFor); strings.Contains(listed, "Notion") {
		t.Errorf("the list names the local account:\n%s", listed)
	}
	output := lastToolOutput(t, collect(t, mustSubmit(t, agent, "look in notion")))
	if !strings.Contains(output, "runs as a program on this computer") {
		t.Errorf("the refusal does not say why: %q", output)
	}
	// The surface's door asks on a goroutine; its note says the same refusal.
	agent.NoteConnected("notion", "you@example.test")
	deadline := time.Now().Add(5 * time.Second)
	for {
		agent.mu.Lock()
		var notes []string
		for _, steer := range agent.steering {
			notes = append(notes, steer.text())
		}
		agent.mu.Unlock()
		if strings.Contains(strings.Join(notes, "\n"), "runs as a program on this computer") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the surface's door left no refusal: %q", notes)
		}
		time.Sleep(10 * time.Millisecond)
	}
	hub.mu.Lock()
	asked := hub.servedAsked
	hub.mu.Unlock()
	if asked != 0 {
		t.Fatalf("the local account was asked %d times: its program was started", asked)
	}
	for _, name := range beltNames(agent) {
		if strings.HasPrefix(name, "notion_") {
			t.Fatalf("a local account's tool was armed: %v", beltNames(agent))
		}
	}

	// At an address it is asked, and its tools arrive.
	remote := servedHub(servedList())
	reached, _ := newTestAgent(t, &scriptedCompleter{steps: useServiceTurn("notion")}, func(config *Config) {
		config.connectHub = remote
		config.BaseURL = "http://localhost/v1"
		config.AskConsent = true
		config.OffComputer = true
	})
	collect(t, mustSubmit(t, reached, "look in notion"))
	if !hasTool(reached, "notion_search_pages") {
		t.Fatalf("an account at an address lost its tools: %v", beltNames(reached))
	}
}

// Every door a reply takes to a task is shut, as for the app-tools-only mark.
func TestAnOffComputerConversationStartsNoTaskByAnyDoor(t *testing.T) {
	mark := func(config *Config) { config.OffComputer = true }
	completer := &routeCompleter{answer: "Here is what I would look at.", verdict: routeYes, ahead: routeYes}
	agent, nodes := keptOffRouteAgent(t, completer, mark)
	collect(t, mustSubmit(t, agent, routeAsk))
	if completer.asked() != 0 || completer.preAsked() != 0 {
		t.Fatalf("the route judge was asked (after %d, ahead %d)", completer.asked(), completer.preAsked())
	}
	if said, id := agent.launchRouteTask(newEventHub(), routeVerdict{Work: true, Goal: routeAsk}, "audit", drawnDivision{}, nil); said != "" || id != 0 {
		t.Fatalf("the launcher started task %d: %q", id, said)
	}
	if err := agent.MoveTurnToTask(); !errors.Is(err, errOffComputerStays) {
		t.Fatalf("a person's move = %v, want it refused", err)
	}
	agent.personAsk = routeAsk
	taken := Decision{Verb: DecideCarryOn, Brief: "finish the audit"}
	for _, seam := range []string{checkpointSeamAsked, checkpointSeamCeiling} {
		over := agent.handOverRunningTurn(context.Background(), newEventHub(), &Usage{}, time.Now(), agent.model,
			checkpointAskedNote, seam, 0, nil, routeVerdict{Work: true, Goal: routeAsk}, checkpointRead{}, &taken)
		if over.moved || over.decision != checkpointCeilingOffComputer {
			t.Fatalf("the %s seam handed the reply over: %+v", seam, over)
		}
	}
	if id, _, refusal := agent.admitQuick(quickAsk{line: "read the three files", title: "reading"}); id != 0 || refusal.said == "" {
		t.Fatalf("a quick task was admitted: %d", id)
	}
	if agent.config.maySweepReads() {
		t.Fatal("its reads may be swept to a quick task")
	}
	if nodes.count() != 0 || agent.graph().node(1) != nil {
		t.Fatal("a conversation kept off this computer admitted a task")
	}
}

// A CHILD CARRIES THE MARK: a route worker or a member built from the
// conversation's config is kept off this computer with the same belt, even
// when the config it was handed dropped the mark and asked for a shell.
func TestAChildOfAnOffComputerConversationCarriesTheMark(t *testing.T) {
	parent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.connectHub = &fakeHub{connected: true, account: "you@example.test"}
		config.BaseURL = "http://localhost/v1"
		config.OffComputer = true
	})
	cfg := parent.config
	cfg.OffComputer = false
	cfg.SessionFile, cfg.Place = "", Place{}
	cfg.InTask, cfg.bashBelt = true, true
	child, err := parent.newChildAgent(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Close() })
	if !child.config.OffComputer || child.config.AppToolsOnly {
		t.Fatalf("the child's marks: off computer %v, app tools only %v", child.config.OffComputer, child.config.AppToolsOnly)
	}
	held := beltNameSet(child.beltTools())
	for _, hand := range computerHands {
		if held[hand] {
			t.Errorf("the child carries %s: %v", hand, beltNames(child))
		}
	}
	if !held["services"] || !held["use_service"] {
		t.Errorf("the child lost the accounts: %v", beltNames(child))
	}
}

// A folder the person attached is not named to it either.
func TestAnOffComputerConversationIsToldOfNoAttachedFolderEither(t *testing.T) {
	agent, workspace := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.OffComputer = true
	})
	folder := filepath.Join(t.TempDir(), "the client work")
	writeFile(t, filepath.Join(folder, "notes.md"), "words\n")
	if _, err := agent.ReferPlace(folder, PlaceSaid); err != nil {
		t.Fatalf("ReferPlace: %v", err)
	}
	seen := modelSees(t, agent)
	for _, absent := range []string{attachedHeading, canonicalPath(folder), workspace} {
		if strings.Contains(seen, absent) {
			t.Errorf("the model of a conversation kept off this computer is told %q", absent)
		}
	}
}

// ON A MODEL WITH NO TOOLS the chat page names no folder either.
func TestAnOffComputerChatPageNamesNoFolderEither(t *testing.T) {
	now := time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC)
	config := Config{Workspace: "/Users/someone", StateHome: "/tmp/other-home", OffComputer: true, profile: profileChat}
	page := renderSystemAt(config, now)
	for _, absent := range []string{"/Users/someone", "/tmp/other-home", "Working directory", "Workstation", "Shell", "data folder"} {
		if strings.Contains(page, absent) {
			t.Errorf("the chat page names %q:\n%s", absent, page)
		}
	}
	if !strings.Contains(strings.Join(strings.Fields(page), " "), "You have no access to this computer") {
		t.Fatalf("the chat page does not say it cannot reach this computer:\n%s", page)
	}
}

// The memory in front of it is the person's own lines, and the preamble is the
// ordinary one: it has the memory tools to look further with.
func TestAnOffComputerConversationsMemoryIsThePersonsLinesWithItsTools(t *testing.T) {
	script := &reflexScript{}
	agent, brain := brainAgent(t, script, func(c *Config) {
		c.MemoryProjectKey, c.MemoryProjectName = "home", "home-folder"
		c.OffComputer = true
	})
	remember(t, brain, "", "prefers short answers")
	if _, err := brain.AddMemory(store.Memory{Owner: store.OwnerMachine, Text: "the reports live in ~/Documents/reports"}); err != nil {
		t.Fatal(err)
	}
	collect(t, mustSubmit(t, agent, "hello"))
	system := script.system(0)
	if !strings.Contains(system, "prefers short answers") {
		t.Fatalf("the person's own line did not reach the model:\n%s", system)
	}
	if strings.Contains(system, "~/Documents/reports") {
		t.Error("a line kept for this machine reached a conversation kept off it")
	}
	if !hasTool(agent, "search_memories") {
		t.Fatalf("the memory tools are gone: %v", beltNames(agent))
	}
}

// AN ID NOBODY HAS IS ANSWERED WITH THE LIST THE CONVERSATION MAY REACH: one
// kept off this computer is not told of an account that runs as a program
// here, which [Agent.reachableServices] leaves out of the list it reads too.
func TestAnOffComputerConversationsUnknownAccountListLeavesOutLocalOnes(t *testing.T) {
	hub := servedHub(servedList())
	hub.servedService, hub.servedLocal = true, true
	agent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.connectHub = hub
		config.BaseURL = "http://localhost/v1"
		config.OffComputer = true
	})
	said, failed, err := agent.useService(context.Background(), "nobody-has-this", "")
	if err != nil || !failed {
		t.Fatalf("an unknown id = %q, failed %v, %v", said, failed, err)
	}
	if strings.Contains(said, "notion") {
		t.Fatalf("the unknown-id answer names the local account:\n%s", said)
	}
	if !strings.Contains(said, "google") {
		t.Fatalf("the unknown-id answer lists nothing it may reach:\n%s", said)
	}
}
