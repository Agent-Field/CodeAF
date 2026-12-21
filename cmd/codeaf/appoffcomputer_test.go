package main

// THE HOME AFI'S MARK, KEPT BY THE APP (owner, 2026-12-20).
//
// agents.create's and crews.root.start's off_computer, and
// agents.set_off_computer for an agent made before (appoffcomputer.go): the
// mark holds at every open and after a restart, rides the agent's views, is
// carried by a member its manager starts, and sends an attached file's words
// rather than its path.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

func TestAnAgentCreatedOffComputerOpensThatWayEveryTime(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir(), OffComputer: true})
	if err != nil {
		t.Fatal(err)
	}
	if !agent.OffComputer || agent.AppToolsOnly {
		t.Fatalf("the made agent says off computer %v, app tools only %v", agent.OffComputer, agent.AppToolsOnly)
	}
	if ask := asks.last(t); !ask.OffComputer || ask.AppToolsOnly || !appLaunchShape(ask).OffComputer || appLaunchShape(ask).AppToolsOnly {
		t.Fatalf("the first open = %+v", ask)
	}
	reopenAgent(t, backend, agent.ID)
	if !asks.last(t).OffComputer {
		t.Fatal("the agent came back with the computer")
	}
	// The fake opener mints one folder, so the ordinary one lives in a
	// backend of its own.
	asks = &openAsks{}
	other := newFakeBackend(newAppRecorder(), asks.open)
	defer other.Close()
	plain, err := mustCreate(t, other, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if plain.OffComputer || asks.last(t).OffComputer {
		t.Fatal("an ordinary agent was opened off the computer")
	}
}

// AN OLDER CONVERSATION IS MARKED AND OPENED AGAIN WITHOUT THE COMPUTER, once;
// one answering is refused busy with the mark kept; one already opened
// app-tools-only keeps its narrower belt.
func TestSetOffComputerKeepsAnOlderConversationOffAndOpensItAgain(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	opened := len(asks.asks)
	got, err := backend.SetOffComputer(agent.ID)
	if err != nil || got != (appwire.OffComputerSet{AgentID: agent.ID, OffComputer: true}) {
		t.Fatalf("set = %+v %v", got, err)
	}
	if len(asks.asks) != opened+1 || !asks.last(t).OffComputer || asks.last(t).AppToolsOnly {
		t.Fatalf("the held conversation was not opened again off the computer (%d opens)", len(asks.asks)-opened)
	}
	if view, err := backend.OpenAgent(agent.ID); err != nil || !view.OffComputer || view.AppToolsOnly {
		t.Fatalf("the open says %+v %v", view.OffComputer, err)
	}
	if _, err := backend.SetOffComputer(agent.ID); err != nil || len(asks.asks) != opened+1 {
		t.Fatalf("marking a marked agent again opened it again (%v)", err)
	}
	reopenAgent(t, backend, agent.ID)
	if !asks.last(t).OffComputer {
		t.Fatal("the marked agent came back with the computer")
	}

	asks = &openAsks{}
	backend = newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	busy, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a, err := backend.find(busy.ID)
	if err != nil {
		t.Fatal(err)
	}
	backend.locked(func() { a.live.running = true })
	opened = len(asks.asks)
	if _, err := backend.SetOffComputer(busy.ID); wireCode(err) != appwire.CodeBusy || len(asks.asks) != opened {
		t.Fatalf("an answering conversation = %v (%d opens)", err, len(asks.asks)-opened)
	}
	if r, err := backend.reach(busy.ID); !r.offComputer || err != nil {
		t.Fatal("a busy refusal lost the mark")
	}
	backend.locked(func() { a.live.running = false })
	if _, err := backend.SetOffComputer(busy.ID); err != nil || len(asks.asks) != opened+1 || !asks.last(t).OffComputer {
		t.Fatalf("after its reply = %v (%d opens)", err, len(asks.asks)-opened)
	}
	if _, err := backend.SetOffComputer("nobody"); wireCode(err) != appwire.CodeNotFound {
		t.Fatalf("an unknown agent = %v", err)
	}

	asks = &openAsks{}
	backend = newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	narrow, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir(), AppToolsOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	opened = len(asks.asks)
	if _, err := backend.SetOffComputer(narrow.ID); err != nil || len(asks.asks) != opened {
		t.Fatalf("an app-tools-only conversation was opened again (%v)", err)
	}
	reopenAgent(t, backend, narrow.ID)
	if !asks.last(t).AppToolsOnly {
		t.Fatal("an app-tools-only conversation lost its narrower belt")
	}
}

// A MEMBER AN OFF-COMPUTER MANAGER STARTS CARRIES THE MARK, the manager's own
// and not the narrower one.
func TestAMemberAnOffComputerManagerStartsCarriesTheMark(t *testing.T) {
	useLocalHome(t)
	b, _ := createdByBackend(t, filepath.Join(t.TempDir(), appStateName))
	b.profileDir = t.TempDir()
	lead, err := b.CreateAgent(appwire.CreateAsk{Workspace: t.TempDir(), Text: "lead", OffComputer: true})
	if err != nil {
		t.Fatal(err)
	}
	crew, err := b.CrewCreate(appwire.CrewCreate{Name: "harbor", Agents: []string{lead.ID}, Manager: lead.ID})
	if err != nil {
		t.Fatal(err)
	}
	team, _, err := b.crewTeam(crew.ID)
	if err != nil {
		t.Fatal(err)
	}
	manager, _ := team.Member(team.Manager)
	if err := b.crewStart(team, manager, teamstore.Entry{Kind: teamstore.KindStart, From: teamstore.FromManager, To: "web", Text: "build it", At: time.Now()}, appMemberAgent(manager)); err != nil {
		t.Fatal(err)
	}
	view, err := b.CrewGet(crew.ID)
	if err != nil {
		t.Fatal(err)
	}
	member := ""
	for _, m := range view.Members {
		if m.Handle == "web" {
			member = m.Agent
		}
	}
	if r, err := b.reach(member); !r.offComputer || r.appToolsOnly || err != nil {
		t.Fatalf("the member's marks = %+v (%v)", r, err)
	}
}

// crews.root.start's off_computer makes the manager it starts with the mark;
// a manager already there is returned as it is.
func TestRootStartMakesAnOffComputerManager(t *testing.T) {
	h := newStartHarness(t)
	got, err := h.b.RootStart(appwire.RootStartAsk{OffComputer: true})
	if err != nil || !got.ManagerCreated {
		t.Fatalf("%+v %v", got, err)
	}
	if r, err := h.b.reach(got.Manager); !r.offComputer || r.appToolsOnly || err != nil {
		t.Fatalf("the manager's marks = %+v (%v)", r, err)
	}
	other := newStartHarness(t)
	plain, err := other.b.RootStart(appwire.RootStartAsk{})
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := other.b.reach(plain.Manager); r.kept() {
		t.Fatal("a root start without the word made a manager kept off")
	}
	again, err := other.b.RootStart(appwire.RootStartAsk{OffComputer: true})
	if err != nil || again.ManagerCreated || again.Manager != plain.Manager {
		t.Fatalf("a repeat made something: %+v %v", again, err)
	}
}

// A FILE ATTACHED IN AN OFF-COMPUTER CONVERSATION IS SENT AS ITS WORDS.
func TestAnOffComputerConversationIsSentAFilesWordsToo(t *testing.T) {
	sent, work := sentMarked(t, appwire.CreateAsk{OffComputer: true})
	if strings.Contains(sent, work) {
		t.Fatalf("a path was sent: %.300q", sent)
	}
	if !strings.Contains(sent, "Attached file notes.txt:\n```\nthe plan is to ship on Friday\n```") {
		t.Fatalf("the file's words were not sent: %.300q", sent)
	}
}

// THE MARK IS SAID BY EVERY VIEW, after a restart too, and of an
// app-tools-only agent as well: one field answers whether it reaches this
// computer.
func TestTheOffComputerMarkIsSaidByTheAgentsViewsAfterARestart(t *testing.T) {
	useLocalHome(t)
	state := filepath.Join(t.TempDir(), appStateName)
	b, _ := createdByBackend(t, state)
	home, err := b.CreateAgent(appwire.CreateAsk{Workspace: t.TempDir(), OffComputer: true})
	if err != nil {
		t.Fatal(err)
	}
	narrow, err := b.CreateAgent(appwire.CreateAsk{Workspace: t.TempDir(), AppToolsOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := b.CreateAgent(appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{home.ID: true, narrow.ID: true, plain.ID: false}
	agents, err := b.ListAgents("")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range agents {
		if a.OffComputer != want[a.ID] {
			t.Fatalf("the list says %s is off computer: %v", a.ID, a.OffComputer)
		}
	}
	fresh, _ := createdByBackend(t, state)
	for id, off := range want {
		view, err := fresh.OpenAgent(id)
		if err != nil {
			t.Fatal(err)
		}
		if view.OffComputer != off {
			t.Fatalf("a fresh process opens %s as off computer: %v, want %v", id, view.OffComputer, off)
		}
	}
}

// THE REAL OPENER: an off-computer turn sends the model no computer tool, and
// its page says it cannot reach this computer.
func TestTheRealOpenerSendsAnOffComputerTurnNoComputerTool(t *testing.T) {
	model, workspace := wakeEnvironment(t, resolvedTempDir(t))
	bucket, err := v3ProjectDir(workspace)
	if err != nil {
		t.Fatal(err)
	}
	dir := writeV3Session(t, bucket, "00000000000000f3", "", time.Time{})
	if err := session.SaveMeta(dir, session.Meta{ID: "00000000000000f3", Workspace: workspace, Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	conn, err := appOpenInProcess(appOpenAsk{Workspace: workspace, Transcript: session.Place{Dir: dir}.Transcript(), OffComputer: true})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	events, err := conn.Conv.Submit(context.Background(), "review the project's recommendation")
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	model.mu.Lock()
	sent := append([]recordedRequest(nil), model.requests...)
	model.mu.Unlock()
	if len(sent) == 0 {
		t.Fatal("the turn sent the model nothing")
	}
	toldOff := false
	for _, request := range sent {
		for _, name := range []string{"bash", "read", "glob", "grep", "write", "edit", "find", "ls"} {
			if request.carriesTool(name) {
				t.Errorf("an off-computer turn sent the model %s", name)
			}
		}
		toldOff = toldOff || strings.Contains(strings.Join(request.texts(), "\n"), "You have no access to this computer")
	}
	if !toldOff {
		t.Error("an off-computer turn's page does not say it cannot reach this computer")
	}
}
