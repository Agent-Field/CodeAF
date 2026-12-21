package main

// WHAT A CONVERSATION KEPT OFF THIS COMPUTER CAN STILL BE HANDED.
//
// The mark (appapptoolsonly.go) takes the engine's tools away; these tests
// hold the doors around it: an attached file reaches it as words and never as
// a path, an older conversation can be marked and is opened again without its
// belt, a member its manager starts is marked too, and a mark that cannot be
// read opens nothing.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

// offComputerFiles writes the files the attachment tests send: words, a
// long file whose limit falls on a two-byte character, and one that is not
// text.
func offComputerFiles(t *testing.T) (work, notes, long, blob string) {
	t.Helper()
	work = t.TempDir()
	notes, long, blob = filepath.Join(work, "notes.txt"), filepath.Join(work, "long.md"), filepath.Join(work, "blob.bin")
	for path, body := range map[string]string{
		notes: "the plan is to ship on Friday\n",
		long:  strings.Repeat("a", appOffComputerFileChars-1) + "é" + "TAIL-NOT-SENT",
		blob:  "PK\x03\x04\x00\x00binary",
	} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return work, notes, long, blob
}

// sentOffComputer sends one message carrying the three files to a new agent
// and answers what the model was handed.
func sentOffComputer(t *testing.T, appToolsOnly bool) (sent, work string) {
	t.Helper()
	return sentMarked(t, appwire.CreateAsk{AppToolsOnly: appToolsOnly})
}

// sentMarked is [sentOffComputer] for an agent made with ask's marks.
func sentMarked(t *testing.T, ask appwire.CreateAsk) (sent, work string) {
	t.Helper()
	conv := &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}}
	var mu sync.Mutex
	var opens, releases int
	rec := newAppRecorder()
	backend := newFakeBackend(rec, fakeOpener(conv, &opens, &releases, &mu))
	defer backend.Close()
	work, notes, long, blob := offComputerFiles(t)
	ask.Workspace = work
	agent, err := mustCreate(t, backend, ask)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, path := range []string{notes, long, blob} {
		chip, err := backend.AddAttachment(agent.ID, appwire.Attachment{Kind: appwire.AttachFile, Path: path}, "")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, chip.ID)
	}
	turn, err := backend.SendWith(agent.ID, "read these", "m-1", ids)
	if err != nil {
		t.Fatal(err)
	}
	appTurnDoneFor(t, rec, turn)
	texts := sentTexts(conv)
	if len(texts) != 1 {
		t.Fatalf("the engine was sent %d messages", len(texts))
	}
	return texts[0], work
}

// A FILE ATTACHED IN A CONVERSATION KEPT OFF THIS COMPUTER IS SENT AS ITS
// WORDS, under its plain name: a long one is cut at a paste's bound and says
// so, one that is not text is a note, and no path of the person's is sent.
// An ordinary conversation is still sent the path, to read with its tools.
func TestAnOffComputerConversationIsSentAFilesWordsNeverItsPath(t *testing.T) {
	sent, work := sentOffComputer(t, true)
	if strings.Contains(sent, work) || strings.Contains(sent, string(filepath.Separator)+"notes.txt") {
		t.Fatalf("a path was sent: %.300q", sent)
	}
	for _, want := range []string{
		"read these\n\nAttached file notes.txt:\n```\nthe plan is to ship on Friday\n```",
		"Attached file long.md:\n```\n" + strings.Repeat("a", appOffComputerFileChars-1) + "é\n```\n(long.md is longer: only its first 200000 characters are in this message.)",
		"Attached file: blob.bin (not text, so its words cannot be read here)",
	} {
		if !strings.Contains(sent, want) {
			t.Fatalf("the message lacks %.120q:\n%.400q", want, sent)
		}
	}
	if strings.Contains(sent, "TAIL-NOT-SENT") {
		t.Fatal("a long file was sent past a paste's bound")
	}
	ordinary, work := sentOffComputer(t, false)
	if !strings.Contains(ordinary, "Attached file: "+filepath.Join(work, "notes.txt")) || strings.Contains(ordinary, "ship on Friday") {
		t.Fatalf("an ordinary conversation was not sent the path: %.300q", ordinary)
	}
}

// THE FIRST MESSAGE OF A NEW ONE CARRIES ITS FILES' WORDS TOO.
func TestAnOffComputerConversationsFirstMessageCarriesItsFilesWords(t *testing.T) {
	conv := &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}}
	var mu sync.Mutex
	var opens, releases int
	rec := newAppRecorder()
	backend := newFakeBackend(rec, fakeOpener(conv, &opens, &releases, &mu))
	defer backend.Close()
	work, notes, _, blob := offComputerFiles(t)
	if _, err := backend.CreateAgent(appwire.CreateAsk{Workspace: work, AppToolsOnly: true, Text: "look", Attachments: []appwire.AttachSource{
		{Kind: appwire.AttachFile, Path: notes},
		{Kind: appwire.AttachFile, Path: blob},
	}}); err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, 30*time.Second, appTurnDone)
	sent := sentTexts(conv)
	want := "look\n\nAttached file notes.txt:\n```\nthe plan is to ship on Friday\n```\n\nAttached file: blob.bin (not text, so its words cannot be read here)"
	if len(sent) != 1 || sent[0] != want {
		t.Fatalf("the engine was sent %q", sent)
	}
}

// A CUT NEVER SPLITS A CHARACTER, and a picture is named as the picture the
// message carries.
func TestAnAttachedFilesWordsAreCutOnACharacter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accents.txt")
	if err := os.WriteFile(path, []byte("a"+strings.Repeat("é", 9)), 0o644); err != nil {
		t.Fatal(err)
	}
	// Three characters read at most sixteen bytes, which ends inside an é.
	if read := appReadAttachedText(path, 3); read.text != "aéé" || read.chars != 3 || !read.cut || read.none != "" {
		t.Fatalf("read = %+v", read)
	}
	if read := appReadAttachedText(filepath.Dir(path), 3); read.none != appAttachedFolder {
		t.Fatalf("a folder = %+v", read)
	}
	if read := appReadAttachedText(path+".gone", 3); read.none != appAttachedGone {
		t.Fatalf("a missing file = %+v", read)
	}
	picture := appAttach{view: appwire.Attachment{ID: "at1", Kind: appwire.AttachFile, Path: "/Users/someone/Pictures/cat.png"}}
	if got := appOffComputerWords("/Users/someone", "", []appAttach{picture}, map[string]bool{"at1": true}); got != "Attached picture: cat.png (it is in this message as a picture)" {
		t.Fatalf("a picture = %q", got)
	}
}

// AN OLDER CONVERSATION IS MARKED AND OPENED AGAIN WITHOUT ITS BELT.
// agents.set_app_tools_only keeps the mark, lets the held conversation go and
// opens it again off the computer; a second ask changes nothing; one that is
// answering is refused busy with the mark kept, and opened again once it ends.
func TestSetAppToolsOnlyKeepsAnOlderConversationOffAndOpensItAgain(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if asks.last(t).AppToolsOnly || openedAppToolsOnly(t, backend, agent.ID) {
		t.Fatal("an ordinary agent started off the computer")
	}
	opened := len(asks.asks)
	got, err := backend.SetAppToolsOnly(agent.ID)
	if err != nil || got != (appwire.AppToolsOnlySet{AgentID: agent.ID, AppToolsOnly: true}) {
		t.Fatalf("set = %+v %v", got, err)
	}
	if len(asks.asks) != opened+1 || !asks.last(t).AppToolsOnly {
		t.Fatalf("the held conversation was not opened again off the computer (%d opens)", len(asks.asks)-opened)
	}
	if !openedAppToolsOnly(t, backend, agent.ID) {
		t.Fatal("the agent's open does not say it is kept off this computer")
	}
	if _, err := backend.SetAppToolsOnly(agent.ID); err != nil || len(asks.asks) != opened+1 {
		t.Fatalf("marking a marked agent again opened it again (%v)", err)
	}
	reopenAgent(t, backend, agent.ID)
	if !asks.last(t).AppToolsOnly {
		t.Fatal("the marked agent came back with the computer")
	}

	// The fake opener mints one folder, so the busy one lives in a backend of
	// its own.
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
	if _, err := backend.SetAppToolsOnly(busy.ID); wireCode(err) != appwire.CodeBusy || len(asks.asks) != opened {
		t.Fatalf("an answering conversation = %v (%d opens)", err, len(asks.asks)-opened)
	}
	if marked, err := backend.appToolsOnly(busy.ID); !marked || err != nil {
		t.Fatal("a busy refusal lost the mark")
	}
	backend.locked(func() { a.live.running = false })
	if _, err := backend.SetAppToolsOnly(busy.ID); err != nil || len(asks.asks) != opened+1 || !asks.last(t).AppToolsOnly {
		t.Fatalf("after its reply = %v (%d opens)", err, len(asks.asks)-opened)
	}
	if _, err := backend.SetAppToolsOnly("nobody"); wireCode(err) != appwire.CodeNotFound {
		t.Fatalf("an unknown agent = %v", err)
	}
}

// openedAppToolsOnly is the mark as an open of the agent says it.
func openedAppToolsOnly(t *testing.T, b *appBackend, id string) bool {
	t.Helper()
	view, err := b.OpenAgent(id)
	if err != nil {
		t.Fatal(err)
	}
	return view.AppToolsOnly
}

// A MEMBER A MANAGER KEPT OFF THIS COMPUTER STARTS IS KEPT OFF IT TOO; an
// ordinary manager's member is not.
func TestAMemberAnOffComputerManagerStartsIsKeptOffToo(t *testing.T) {
	useLocalHome(t)
	for _, offComputer := range []bool{true, false} {
		b, _ := createdByBackend(t, filepath.Join(t.TempDir(), appStateName))
		b.profileDir = t.TempDir()
		lead, err := b.CreateAgent(appwire.CreateAsk{Workspace: t.TempDir(), Text: "lead", AppToolsOnly: offComputer})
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
		if marked, err := b.appToolsOnly(member); marked != offComputer || err != nil {
			t.Fatalf("a member of a manager kept off (%v) is kept off: %v (%v)", offComputer, marked, err)
		}
	}
}

// A MARK THAT CANNOT BE READ OPENS NOTHING: the agent may be one kept off
// this computer, so it is not opened with the whole belt, and its view does
// not claim a mark it could not read.
func TestAnUnreadableMarkOpensNothing(t *testing.T) {
	asks := &openAsks{}
	backend := newFakeBackend(newAppRecorder(), asks.open)
	state := filepath.Join(t.TempDir(), appStateName)
	backend.state = &appState{path: state}
	defer backend.Close()
	agent, err := mustCreate(t, backend, appwire.CreateAsk{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a, err := backend.find(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.gate.Lock()
	backend.release(a)
	a.gate.Unlock()
	if err := os.WriteFile(state, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	backend.state.mu.Lock()
	backend.state.loaded, backend.state.file = false, appStateFile{}
	backend.state.mu.Unlock()
	opened := len(asks.asks)
	if _, _, err := backend.ensure(a); wireCode(err) != appwire.CodeEngine {
		t.Fatalf("an unreadable mark opened the agent: %v", err)
	}
	if len(asks.asks) != opened {
		t.Fatal("an unreadable mark opened the agent with the computer")
	}
	if backend.appToolsOnlyShown(agent.ID) {
		t.Fatal("an unreadable mark was shown as kept")
	}
}

// THE MARK IS SAID BY EVERY VIEW OF THE AGENT, after a restart too: the
// desktop's panel says the conversation cannot reach this computer only of
// one whose row or open says it is kept off.
func TestTheMarkIsSaidByTheAgentsViewsAfterARestart(t *testing.T) {
	useLocalHome(t)
	state := filepath.Join(t.TempDir(), appStateName)
	b, _ := createdByBackend(t, state)
	marked, err := b.CreateAgent(appwire.CreateAsk{Workspace: t.TempDir(), Text: "older"})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := b.CreateAgent(appwire.CreateAsk{Workspace: t.TempDir(), Text: "plain"})
	if err != nil {
		t.Fatal(err)
	}
	if marked.AppToolsOnly || plain.AppToolsOnly {
		t.Fatal("an ordinary agent was created marked")
	}
	// Its first turn may still be ending: busy is asked again, as the desktop
	// does.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		_, err := b.SetAppToolsOnly(marked.ID)
		if err == nil {
			break
		}
		if wireCode(err) != appwire.CodeBusy || time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	agents, err := b.ListAgents("")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, a := range agents {
		listed[a.ID] = a.AppToolsOnly
	}
	if len(listed) != 2 || !listed[marked.ID] || listed[plain.ID] {
		t.Fatalf("the list says the marks are %v", listed)
	}
	// A fresh process knows the agents only by their folders, so what it says
	// of the mark is read from the app's state file.
	fresh, _ := createdByBackend(t, state)
	for id, want := range map[string]bool{marked.ID: true, plain.ID: false} {
		if got := openedAppToolsOnly(t, fresh, id); got != want {
			t.Fatalf("a fresh process opens %s as kept off: %v, want %v", id, got, want)
		}
	}
}
