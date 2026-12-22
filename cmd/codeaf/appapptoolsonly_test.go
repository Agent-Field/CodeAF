package main

// AN AGENT THE APP KEEPS OFF THIS COMPUTER STAYS OFF IT AT EVERY OPEN.
//
// The walkthrough of 2026-12-20 found a private task chat searching the home
// folder. agents.create's app_tools_only is the app's word for an agent that
// must never have the computer; these tests hold that the word reaches the
// conversation's launch at its first open and at a reopen, that a private task
// chat made before the word is kept off too, and that an ordinary agent is not.

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// openAsks is an opener that records every open's ask.
type openAsks struct {
	mu   sync.Mutex
	asks []appOpenAsk
}

func (o *openAsks) open(ask appOpenAsk) (*appConn, error) {
	o.mu.Lock()
	o.asks = append(o.asks, ask)
	o.mu.Unlock()
	// Built here, as [appOpenInProcess] builds every conversation it does not
	// join: the marks it was asked for are the belt it opened with.
	return &appConn{Conv: &fakeConversation{model: "profile/default"}, Workspace: ask.Workspace, Transcript: appFakeTranscript, Assembled: true, Release: func() {}}, nil
}

func (o *openAsks) last(t *testing.T) appOpenAsk {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.asks) == 0 {
		t.Fatal("nothing was opened")
	}
	return o.asks[len(o.asks)-1]
}

// reopenAgent lets the agent's conversation go and opens it again, as a send after
// an idle release or a restart does.
func reopenAgent(t *testing.T, backend *appBackend, id string) {
	t.Helper()
	a, err := backend.find(id)
	if err != nil {
		t.Fatal(err)
	}
	a.gate.Lock()
	backend.release(a)
	a.gate.Unlock()
	if _, _, err := backend.ensure(a); err != nil {
		t.Fatal(err)
	}
}

func TestAnAgentCreatedAppToolsOnlyOpensOffTheComputerEveryTime(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir(), AppToolsOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if !asks.last(t).AppToolsOnly {
		t.Fatal("the first open of an app-tools-only agent was asked with the computer")
	}
	if shape := appLaunchShape(asks.last(t)); !shape.AppToolsOnly {
		t.Fatalf("the launch the engine is handed leaves the computer on: %+v", shape)
	}
	reopenAgent(t, backend, agent.ID)
	if !asks.last(t).AppToolsOnly {
		t.Fatal("a reopened app-tools-only agent came back with the computer")
	}
	// The mark goes with the agent, as its other marks do.
	backend.forgetMarks(agent.ID)
	if marked, err := backend.appToolsOnly(agent.ID); marked || err != nil {
		t.Fatal("a forgotten agent's mark was kept")
	}
}

func TestAPrivateTaskChatOpensOffTheComputerWithoutTheMark(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if asks.last(t).AppToolsOnly {
		t.Fatal("an ordinary agent was opened off the computer")
	}
	if shape := appLaunchShape(asks.last(t)); shape.AppToolsOnly {
		t.Fatal("an ordinary agent's launch keeps it off the computer")
	}
	// A task chat an older app made and called private.
	if err := backend.keepPrivateTaskChat(agent.ID); err != nil {
		t.Fatal(err)
	}
	reopenAgent(t, backend, agent.ID)
	if !asks.last(t).AppToolsOnly {
		t.Fatal("a private task chat was reopened with the computer")
	}
}

func TestAPrivateTaskChatByTitleOpensOffTheComputer(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a, err := backend.find(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	backend.locked(func() { a.view.Title = privateTaskAfiTitle })
	reopenAgent(t, backend, agent.ID)
	if !asks.last(t).AppToolsOnly {
		t.Fatal("a chat titled as a private task chat was reopened with the computer")
	}
}

// THE WHOLE ROAD, ON THE REAL OPENER. An agent opened app-tools-only through
// the app's own in-process opener sends the model no engine tool and a page
// that says it cannot reach this computer; the same conversation opened
// without the word still carries the shell. The model is a local recorder,
// so nothing is paid for.
func TestTheRealOpenerSendsAnAppToolsOnlyTurnNoEngineTool(t *testing.T) {
	model, workspace := wakeEnvironment(t, resolvedTempDir(t))
	bucket, err := v3ProjectDir(workspace)
	if err != nil {
		t.Fatal(err)
	}
	// turn opens one conversation, sends it one message, and answers every
	// request the model was sent for it: the turn's, and any namer's.
	turn := func(id string, appToolsOnly bool) []recordedRequest {
		t.Helper()
		dir := writeV3Session(t, bucket, id, "", time.Time{})
		if err := session.SaveMeta(dir, session.Meta{ID: id, Workspace: workspace, Created: time.Now()}); err != nil {
			t.Fatal(err)
		}
		conn, err := appOpenInProcess(appOpenAsk{Workspace: workspace, Transcript: session.Place{Dir: dir}.Transcript(), AppToolsOnly: appToolsOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		model.mu.Lock()
		before := len(model.requests)
		model.mu.Unlock()
		events, err := conn.Conv.Submit(context.Background(), "review the project's recommendation")
		if err != nil {
			t.Fatal(err)
		}
		for range events {
		}
		model.mu.Lock()
		defer model.mu.Unlock()
		sent := append([]recordedRequest(nil), model.requests[before:]...)
		if len(sent) == 0 {
			t.Fatal("the turn sent the model nothing")
		}
		return sent
	}

	toldOff := false
	for _, request := range turn("00000000000000f1", true) {
		for _, name := range []string{"bash", "read", "glob", "grep", "write", "edit", "web_fetch", "web_search"} {
			if request.carriesTool(name) {
				t.Errorf("an app-tools-only turn sent the model %s", name)
			}
		}
		toldOff = toldOff || strings.Contains(strings.Join(request.texts(), "\n"), "You have no access to this computer")
	}
	if !toldOff {
		t.Error("an app-tools-only turn's page does not say it cannot reach this computer")
	}
	shell := false
	for _, request := range turn("00000000000000f2", false) {
		shell = shell || request.carriesTool("bash")
	}
	if !shell {
		t.Error("the same opener without the word lost the shell, so the test proves nothing")
	}
}
