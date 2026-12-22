package main

// A CONVERSATION THE APP KEEPS OFF THIS COMPUTER IS OPENED HERE OR NOT AT ALL
// (review of 2026-12-21). Another window's join would keep that window's belt
// (engine.go's JoinedWith carries only a shell call's live output), so a kept
// conversation another window holds is refused, never joined; and the marks a
// held conversation was opened under count only for an open this process
// built.

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestAConversationTheAppKeepsOffThisComputerIsNeverJoinedFromAnotherWindow(t *testing.T) {
	workspace, transcript := appJoinTestChat(t)
	appJoinTestBudget(t, 200*time.Millisecond)
	hellos := make(chan remote.Hello, 8)
	appJoinTestHost(t, workspace, func(conn net.Conn) {
		var frame remote.Frame
		if err := json.NewDecoder(conn).Decode(&frame); err != nil {
			return
		}
		var hello remote.Hello
		_ = json.Unmarshal(frame.Payload, &hello)
		hellos <- hello
		_, _ = io.Copy(io.Discard, conn)
	})
	b := newFakeBackend(newAppRecorder(), appOpenInProcess)
	b.profileDir = t.TempDir()
	t.Cleanup(func() { _ = b.Close() })
	id := appAgentID(transcript)
	for _, mark := range []func(string) error{b.keepAppToolsOnly, b.keepOffComputer} {
		if err := mark(id); err != nil {
			t.Fatal(err)
		}
		_, err := b.OpenAgent(id)
		var wire *appwire.Error
		if !errors.As(err, &wire) || wire.Code != appwire.CodeConflict || wire.Message != appKeptHeldElsewhere {
			t.Fatalf("a kept conversation another window holds opened with %v", err)
		}
		select {
		case hello := <-hellos:
			t.Fatalf("a kept conversation was joined from the window that holds it: %+v", hello)
		default:
		}
		if a, err := b.find(id); err != nil || b.liveOf(a) != nil {
			t.Fatalf("the app holds the refused conversation (%v)", err)
		}
		if !session.InUse(transcript) {
			t.Fatal("the refusal took the journal from its writer")
		}
	}

	// THE SAME CONVERSATION UNMARKED IS JOINED THERE, as before: its window
	// is asked, and holds it.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = appJoinExisting(appOpenAsk{Workspace: workspace, Transcript: transcript}, nil)
	}()
	select {
	case hello := <-hellos:
		if !hello.Join || hello.Session != transcript {
			t.Fatalf("the ordinary open was not a join: %+v", hello)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an ordinary open did not ask the window that holds it")
	}
	wg.Wait()
}

// joinedThenBuilt opens the first time as a join would, then as this process
// builds a conversation.
type joinedThenBuilt struct {
	mu    sync.Mutex
	asks  []appOpenAsk
	built []bool
}

func (o *joinedThenBuilt) open(ask appOpenAsk) (*appConn, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	built := len(o.asks) > 0
	o.asks = append(o.asks, ask)
	o.built = append(o.built, built)
	return &appConn{Conv: &fakeConversation{model: "profile/default"}, Workspace: ask.Workspace, Transcript: appFakeTranscript, Assembled: built, Release: func() {}}, nil
}

func (o *joinedThenBuilt) opens() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.asks)
}

func TestTheMarksAHeldConversationWasOpenedUnderCountOnlyForAnOpenThisProcessBuilt(t *testing.T) {
	for _, c := range []struct {
		name   string
		create appwire.CreateAsk
		set    func(*appBackend, string) error
		kept   func(appReach) bool
	}{
		{"app tools only", appwire.CreateAsk{AppToolsOnly: true}, func(b *appBackend, id string) error { _, err := b.SetAppToolsOnly(id); return err }, func(r appReach) bool { return r.appToolsOnly }},
		{"off computer", appwire.CreateAsk{OffComputer: true}, func(b *appBackend, id string) error { _, err := b.SetOffComputer(id); return err }, appReach.kept},
	} {
		t.Run(c.name, func(t *testing.T) {
			opener := &joinedThenBuilt{}
			b := newFakeBackend(newAppRecorder(), opener.open)
			defer b.Close()
			c.create.Workspace = t.TempDir()
			agent, err := mustCreate(t, b, c.create)
			if err != nil {
				t.Fatal(err)
			}
			a, err := b.find(agent.ID)
			if err != nil {
				t.Fatal(err)
			}
			var opened appReach
			b.locked(func() { opened = a.openedReach })
			if c.kept(opened) {
				t.Fatal("a joined conversation was taken as opened off this computer")
			}
			if err := c.set(b, agent.ID); err != nil {
				t.Fatal(err)
			}
			if opener.opens() != 2 {
				t.Fatalf("marking a joined conversation opened it %d times; it must be opened again here", opener.opens())
			}
			b.locked(func() { opened = a.openedReach })
			if !c.kept(opened) {
				t.Fatal("the conversation opened again here does not carry its mark")
			}
		})
	}
}
