package session

// NOTHING AN APP CONVERSATION KEPT OFF THIS COMPUTER STARTS REACHES IT EITHER.
//
// The belt of such a conversation is the app's own tools (tools_app_only.go),
// but a belt is only one door. A words-only turn passes every gate of the
// route judge, whose task runs a worker on this computer with the whole belt;
// a person's move and the hand-over seam start the same worker; a child agent
// built from the conversation's config used to drop the mark; the chat page
// named the working directory; the attached-folders block and the memory kept
// for this machine named places on the disk. These tests hold each of those
// shut by name.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/approval"
	"github.com/Agent-Field/codeaf/internal/roles"
	"github.com/Agent-Field/codeaf/internal/store"
)

// offComputerRouteAgent is [routeAgent] as the desktop opens an Afi
// conversation: it asks consent, only the person moves a reply, and it is kept
// off this computer.
func offComputerRouteAgent(t *testing.T, completer Completer) (*Agent, *ran) {
	t.Helper()
	return keptOffRouteAgent(t, completer, func(config *Config) { config.AppToolsOnly = true })
}

// keptOffRouteAgent is [offComputerRouteAgent] under whichever mark keeps it
// off this computer.
func keptOffRouteAgent(t *testing.T, completer Completer, mark func(*Config)) (*Agent, *ran) {
	t.Helper()
	runs := &routeRun{}
	agent, _ := newTestAgent(t, completer, func(config *Config) {
		config.AskConsent = true
		config.HandOverOnAsk = true
		mark(config)
		config.ApprovalPolicy = &approval.Policy{Default: approval.ActionAllow}
		config.OrchestrateRunner = runs.start
		config.RolesSource = tierSettings(map[string]string{
			roles.TierKey(roles.TierLow):          routeScreenModel,
			roles.PinKey(roles.RoleRouterConfirm): routeConfirmModel,
			roles.TierKey(roles.TierMastermind):   routeConfirmModel,
		})
	})
	nodes := &ran{}
	stubbedGraph(agent, func(node *TaskNode) { nodes.add(node.id) })
	return agent, nodes
}

// A substantial request answered in words is the one turn the route judge
// starts work after (route_judge_test.go's TestTheJudgeStartsWorkAfterAToolLessTurn).
// Kept off this computer, nobody is asked and nothing is admitted.
func TestAnOffComputerConversationsRouteJudgeStartsNoTask(t *testing.T) {
	completer := &routeCompleter{answer: "Here is what I would look at.", verdict: routeYes, ahead: routeYes}
	agent, nodes := offComputerRouteAgent(t, completer)
	events, err := agent.Submit(context.Background(), routeAsk)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	collected := collect(t, events)
	if _, ok := firstOfKind(collected, EventTurnDone); !ok {
		t.Fatalf("the turn never ended: %v", kinds(collected))
	}
	if completer.asked() != 0 || completer.preAsked() != 0 {
		t.Fatalf("the route judge was asked (after %d, ahead %d) about a conversation kept off this computer", completer.asked(), completer.preAsked())
	}
	if notice := routeNotice(collected); notice != "" {
		t.Fatalf("the turn said it started work: %q", notice)
	}
	if nodes.count() != 0 || agent.graph().node(1) != nil {
		t.Fatal("a conversation kept off this computer admitted a task")
	}
	// The launcher itself is the last door, for a road that forgets the gates.
	if said, id := agent.launchRouteTask(newEventHub(), routeVerdict{Work: true, Goal: routeAsk}, "audit", drawnDivision{}, nil); said != "" || id != 0 {
		t.Fatalf("the launcher started task %d: %q", id, said)
	}
	if agent.graph().node(1) != nil {
		t.Fatal("the launcher admitted a node")
	}
}

// The person's move and the hand-over seam are the other two roads a reply
// takes to a task, and both are shut.
func TestAnOffComputerConversationsReplyIsNeverHandedOver(t *testing.T) {
	completer := &routeCompleter{handoff: "finish the audit of the pricing code"}
	agent, nodes := offComputerRouteAgent(t, completer)
	if err := agent.MoveTurnToTask(); !errors.Is(err, errOffComputerStays) {
		t.Fatalf("a person's move = %v, want it refused", err)
	}
	if agent.moveAsked.Load() {
		t.Fatal("the move was taken for the next boundary")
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

// THE FLOOR UNDER EVERY DOOR: a child built from such a conversation is kept off
// the computer too, even when the config it was handed did not say so (a task
// worker's is built fresh, task_run.go), and its belt carries no engine hand.
func TestAChildOfAnOffComputerConversationIsKeptOffToo(t *testing.T) {
	parent, _ := newTestAgent(t, &scriptedCompleter{}, func(config *Config) { config.AppToolsOnly = true })
	cfg := parent.config
	cfg.AppToolsOnly = false
	cfg.SessionFile, cfg.Place = "", Place{}
	// A task worker, on the bash belt every worker carries by default
	// (bashbelt.go): the shape that is asked before every other.
	cfg.InTask, cfg.bashBelt = true, true
	child, err := parent.newChildAgent(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Close() })
	if !child.config.AppToolsOnly {
		t.Fatal("the child lost the mark")
	}
	if names := beltNames(child); len(names) != 0 {
		t.Fatalf("the child of a conversation kept off this computer carries %v", names)
	}
	// And a child of an ordinary conversation keeps its hands.
	plain, _ := newTestAgent(t, &scriptedCompleter{}, nil)
	ordinary := plain.config
	ordinary.SessionFile, ordinary.Place = "", Place{}
	ordinary.InTask, ordinary.bashBelt = true, true
	sibling, err := plain.newChildAgent(ordinary)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sibling.Close() })
	if sibling.config.AppToolsOnly || !hasTool(sibling, "bash") {
		t.Fatalf("an ordinary child lost its belt: %v", beltNames(sibling))
	}
}

// ON A MODEL WITH NO TOOLS the conversation reads the chat page, and that page
// named the working directory, the shell and codeaf's own data folder. Kept
// off this computer it names none of them, and says it cannot reach it.
func TestAnOffComputerChatPageNamesNoFolder(t *testing.T) {
	now := time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC)
	config := Config{Workspace: "/Users/someone", StateHome: "/tmp/other-home", AppToolsOnly: true, profile: profileChat}
	page := renderSystemAt(config, now)
	words := strings.Join(strings.Fields(page), " ")
	for _, absent := range []string{"/Users/someone", "/tmp/other-home", "Working directory", "Workstation", "Shell", "data folder"} {
		if strings.Contains(page, absent) {
			t.Errorf("the chat page names %q:\n%s", absent, page)
		}
	}
	for _, want := range []string{"You have no access to this computer", "only when they attach it to a message", "- Now: 2026-12-20 18:00"} {
		if !strings.Contains(words, want) {
			t.Errorf("the chat page does not say %q:\n%s", want, page)
		}
	}
	// The same page without the mark still says where it stands.
	config.AppToolsOnly = false
	if plain := renderSystemAt(config, now); !strings.Contains(plain, "Working directory: /Users/someone") {
		t.Fatalf("the ordinary chat page lost its facts, so this test proves nothing:\n%s", plain)
	}
}

// A folder the person attached is named to an ordinary conversation by its
// path, with an instruction to list and read it (placescontext.go). Kept off
// this computer, nothing about it reaches the model.
func TestAnOffComputerConversationIsToldOfNoAttachedFolder(t *testing.T) {
	agent, workspace := newTestAgent(t, &scriptedCompleter{}, func(config *Config) {
		config.AppToolsOnly = true
	})
	folder := filepath.Join(t.TempDir(), "the client work")
	writeFile(t, filepath.Join(folder, "notes.md"), "words\n")
	if _, err := agent.ReferPlace(folder, PlaceSaid); err != nil {
		t.Fatalf("ReferPlace: %v", err)
	}
	seen := modelSees(t, agent)
	for _, absent := range []string{attachedHeading, canonicalPath(folder), workspace, "`ls`"} {
		if strings.Contains(seen, absent) {
			t.Errorf("the model of a conversation kept off this computer is told %q", absent)
		}
	}
}

// What the conversation keeps rides in front of the model, and the lines kept
// for this machine or for the folder it was opened in are about this computer.
// Kept off it, the person's own lines ride alone, and the preamble names no
// memory tool it does not carry.
func TestAnOffComputerConversationsMemoryIsThePersonsOwnLines(t *testing.T) {
	script := &reflexScript{}
	agent, brain := brainAgent(t, script, func(c *Config) {
		c.MemoryProjectKey, c.MemoryProjectName = "home", "home-folder"
		c.AppToolsOnly = true
	})
	remember(t, brain, "", "prefers short answers")
	if _, err := brain.AddMemory(store.Memory{Owner: store.OwnerMachine, Text: "the reports live in ~/Documents/reports"}); err != nil {
		t.Fatal(err)
	}
	if _, err := brain.AddMemory(store.Memory{Owner: store.OwnerProject("home"), Text: "the budget sheet is ~/Desktop/budget.xlsx", ProjectName: "home-folder"}); err != nil {
		t.Fatal(err)
	}
	collect(t, mustSubmit(t, agent, "hello"))
	system := script.system(0)
	if !strings.Contains(system, "prefers short answers") {
		t.Fatalf("the person's own line did not reach the model:\n%s", system)
	}
	for _, absent := range []string{"~/Documents/reports", "~/Desktop/budget.xlsx", "For this machine", "For this project", "search_memories"} {
		if strings.Contains(system, absent) {
			t.Errorf("message[0] of a conversation kept off this computer carries %q", absent)
		}
	}
}
