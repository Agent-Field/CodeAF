package main

// A MARKED CONVERSATION IS SAID KEPT ONLY ONCE IT IS HELD WITH ITS MARK
// (review round 4, 2026-12-21).
//
// One another process holds has the belt that process gave it, so marking it
// answers conflict and every view and crew counts it as one that can use this
// computer; the same holds when the app let it go to open it again and that
// open was refused. A held conversation is let go to be opened again only
// when nothing runs on it: no turn, pass, adopted steer, or work it waits on,
// asked again after the readers it waited for are gone. It is opened again
// when that work settles or the pass ends, and what was queued behind it
// stays queued until then.

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/filelock"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

// beltTranscript is a real transcript file in a folder named for id.
func beltTranscript(t *testing.T, id string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), id, "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// holdJournal takes transcript's journal lock as another process would, and
// answers the function that lets it go.
func holdJournal(t *testing.T, transcript string) func() {
	t.Helper()
	f, err := os.OpenFile(transcript, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := filelock.Lock(f, true, true); err != nil {
		f.Close()
		t.Fatal(err)
	}
	var once sync.Once
	return func() { once.Do(func() { _ = filelock.Unlock(f); _ = f.Close() }) }
}

// beltSays is what a row and a kept crew say of agent id.
func beltSays(t *testing.T, backend *appBackend, id, transcript string) (rowKept, crewReaches bool) {
	t.Helper()
	listed := appwire.Agent{ID: id}
	backend.dressState(&listed)
	reaches, err := appReachesComputer(teamstore.Member{File: transcript})
	if err != nil {
		t.Fatal(err)
	}
	return listed.OffComputer, reaches
}

func TestAMarkOnAConversationAnotherProcessHoldsIsNotSaidKept(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	appClientToolsBackend.Store(backend)
	defer appClientToolsBackend.CompareAndSwap(backend, nil)
	for _, mark := range []string{"off_computer", "app_tools_only"} {
		agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		a, _ := backend.find(agent.ID)
		transcript := beltTranscript(t, agent.ID)
		backend.locked(func() { a.transcript = transcript })
		backend.release(a)
		let := holdJournal(t, transcript)
		var setErr error
		if mark == "off_computer" {
			_, setErr = backend.SetOffComputer(agent.ID)
		} else {
			_, setErr = backend.SetAppToolsOnly(agent.ID)
		}
		if wireCode(setErr) != appwire.CodeConflict {
			t.Fatalf("%s while another process holds it: want conflict, got %v", mark, setErr)
		}
		if row, reaches := beltSays(t, backend, agent.ID, transcript); row || !reaches {
			t.Fatalf("%s: held elsewhere, the row says kept %v and a crew reads reaches %v", mark, row, reaches)
		}
		let()
		if row, reaches := beltSays(t, backend, agent.ID, transcript); !row || reaches {
			t.Fatalf("%s: let go elsewhere, the row says kept %v and a crew reads reaches %v", mark, row, reaches)
		}
	}
}

func TestAReopenRefusedBecauseAnotherProcessTookItIsNotSaidKept(t *testing.T) {
	var mu sync.Mutex
	var transcript string
	opens := 0
	var let func()
	backend := newFakeBackend(newAppRecorder(), func(ask appOpenAsk) (*appConn, error) {
		mu.Lock()
		defer mu.Unlock()
		opens++
		if opens > 1 {
			// Another window took the journal between the let-go and the open.
			let = holdJournal(t, transcript)
			return nil, appwire.Errorf(appwire.CodeConflict, "%s", appKeptHeldElsewhere)
		}
		return &appConn{Conv: &fakeConversation{model: "profile/default"}, Workspace: ask.Workspace, Transcript: appFakeTranscript, Assembled: true, Release: func() {}}, nil
	})
	defer backend.Close()
	appClientToolsBackend.Store(backend)
	defer appClientToolsBackend.CompareAndSwap(backend, nil)
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := backend.find(agent.ID)
	mu.Lock()
	transcript = beltTranscript(t, agent.ID)
	mu.Unlock()
	backend.locked(func() { a.transcript = transcript })
	if _, err := backend.SetOffComputer(agent.ID); err == nil {
		t.Fatal("a refused reopen answered kept")
	}
	mu.Lock()
	held := let
	mu.Unlock()
	if held == nil {
		t.Fatal("the conversation was not opened again")
	}
	defer held()
	var live bool
	backend.locked(func() { live = a.live != nil })
	if live {
		t.Fatal("the app still holds it after a refused reopen")
	}
	if row, reaches := beltSays(t, backend, agent.ID, transcript); row || !reaches {
		t.Fatalf("after a refused reopen the row says kept %v and a crew reads reaches %v", row, reaches)
	}
}

func TestATurnThatStartsWhileReadersFinishKeepsTheConversationHeld(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := backend.find(agent.ID)
	var live *appLive
	var endRead func()
	backend.locked(func() { live = a.live; endRead = backend.pinReaderLocked(a) })
	for _, start := range []func(){
		func() { live.running = true },
		func() { live.adopting++ },
	} {
		backend.waitReaders = func(done <-chan struct{}) {
			// While the let-go waits for its reader, something starts.
			backend.locked(start)
			endRead()
			<-done
		}
		opened := len(asks.asks)
		if _, err := backend.SetOffComputer(agent.ID); wireCode(err) != appwire.CodeBusy {
			t.Fatalf("want busy once a turn started while readers finished, got %v", err)
		}
		var same, releasing bool
		backend.locked(func() { same, releasing = a.live == live, a.releasing })
		if !same || releasing || len(asks.asks) != opened {
			t.Fatalf("the conversation was let go under its turn (held %v, releasing %v, %d opens)", same, releasing, len(asks.asks)-opened)
		}
		backend.locked(func() { live.running, live.adopting = false, 0; endRead = backend.pinReaderLocked(a) })
	}
	endRead()
}

func TestWorkAConversationWaitsOnKeepsItHeldUntilItSettles(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := backend.find(agent.ID)
	var live *appLive
	var conv *fakeConversation
	backend.locked(func() { live = a.live; conv = live.conn.Conv.(*fakeConversation) })
	conv.mu.Lock()
	conv.jobs = []session.JobNotice{{ID: 1, State: session.JobRunning}}
	conv.mu.Unlock()
	opened := len(asks.asks)
	if _, err := backend.SetOffComputer(agent.ID); wireCode(err) != appwire.CodeBusy {
		t.Fatalf("want busy while a process it waits on runs, got %v", err)
	}
	// Its reply ends with the process still running: it stays held.
	backend.sendQueued(a, live)
	if len(asks.asks) != opened {
		t.Fatal("the reply's end let go of a conversation whose process still runs")
	}
	conv.mu.Lock()
	conv.jobs = []session.JobNotice{{ID: 1, State: session.JobDone}}
	conv.mu.Unlock()
	backend.workEvent(agent.ID, live, session.Event{Kind: session.EventJobUpdate, Job: &session.JobNotice{ID: 1, State: session.JobDone}})
	waitOpens(t, asks, opened+1)
	if !asks.last(t).OffComputer {
		t.Fatal("the process's end opened it again without its mark")
	}
}

func TestACompactionsEndOpensAHeldConversationAgainWithItsMark(t *testing.T) {
	conv := &compactConversation{fakeConversation: &fakeConversation{}, release: make(chan struct{})}
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), func(ask appOpenAsk) (*appConn, error) {
		asks.mu.Lock()
		asks.asks = append(asks.asks, ask)
		asks.mu.Unlock()
		return &appConn{Conv: conv, Workspace: ask.Workspace, Transcript: appFakeTranscript, Assembled: true, Release: func() {}}, nil
	})
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.CompactAgent(agent.ID); err != nil {
		t.Fatal(err)
	}
	opened := len(asks.asks)
	if _, err := backend.SetOffComputer(agent.ID); wireCode(err) != appwire.CodeBusy {
		t.Fatalf("want busy during a compaction, got %v", err)
	}
	close(conv.release)
	waitOpens(t, asks, opened+1)
	if !asks.last(t).OffComputer {
		t.Fatal("the compaction's end opened it again without its mark")
	}
}

func TestAQueuedMessageStaysQueuedWhenTheReopenIsRefused(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := backend.find(agent.ID)
	var live *appLive
	backend.locked(func() { live = a.live; live.running = true })
	if _, err := backend.SetOffComputer(agent.ID); wireCode(err) != appwire.CodeBusy {
		t.Fatalf("want busy, got %v", err)
	}
	if _, err := backend.QueueMessage(agent.ID, appwire.AgentMessage{Text: "the queued words"}); err != nil {
		t.Fatal(err)
	}
	if n := len(backend.queued(a)); n != 1 {
		t.Fatalf("%d queued", n)
	}
	// The reply ends while a pass runs: the conversation cannot be opened
	// again yet, and the queued message waits for it.
	backend.locked(func() { live.running, live.compacting = false, true })
	backend.sendQueued(a, live)
	if n := len(backend.queued(a)); n != 1 {
		t.Fatalf("a refused reopen took the queued message (%d left)", n)
	}
	opened := len(asks.asks)
	backend.locked(func() { live.compacting = false })
	backend.sendQueued(a, live)
	if len(asks.asks) != opened+1 || !asks.last(t).OffComputer || len(backend.queued(a)) != 0 {
		t.Fatalf("once free it was not opened again and sent (%d opens, %d queued)", len(asks.asks)-opened, len(backend.queued(a)))
	}
}

// waitOpens waits until asks holds want opens.
func waitOpens(t *testing.T, asks *openAsks, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		asks.mu.Lock()
		n := len(asks.asks)
		asks.mu.Unlock()
		if n >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(errors.New("the conversation was not opened again"))
		}
		time.Sleep(5 * time.Millisecond)
	}
}
