package main

import (
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/knowledgefixture"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLibraryReadsTheTerminalVaultAndProtectsHumanEdits(t *testing.T) {
	profile := t.TempDir()
	v := knowledge.Open(profile)
	fixture := `{"relations":[],"sources":{"s":{"id":"s","session":"chat","text":"Use port 8443","role":"user","ts":"2026-11-01T12:00:00Z"}},"claims":[{"id":"claim","text":"Use port 8443","scope":"codeaf","kind":"fact","status":"active","evidence":[{"source":"s","quote":"Use port 8443"}]}],"notes":[{"id":"relay","title":"Relay","kind":"subject","scope":"codeaf","folder":["codeaf","Engine"],"claims":["claim"],"sections":[{"heading":"Ports","paragraphs":[{"text":"Use port 8443","claims":["claim"],"evidence":[{"source":"s","quote":"Use port 8443"}],"inline_links":[]}]}],"links":[]}]}`
	longSummary := strings.Repeat("界", 241)
	fixture = strings.Replace(fixture, `"text":"Use port 8443","claims":`, `"text":"`+longSummary+`","claims":`, 1)
	if e := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(fixture), 0600); e != nil {
		t.Fatal(e)
	}
	b := &appBackend{profileDir: profile}
	snapshot, e := b.KnowledgeSnapshot()
	if e != nil || len(snapshot.Pages) != 1 || snapshot.Pages[0].ID != "relay" {
		t.Fatalf("snapshot identity: %v, %v", snapshot.Pages, e)
	}
	if want := strings.Repeat("界", 239) + "…"; snapshot.Pages[0].Summary != want {
		t.Fatalf("clipped summary must end with an ellipsis, got %q", snapshot.Pages[0].Summary)
	}
	page, e := b.KnowledgeRead("relay")
	if e != nil || page.Sources["s"].Session != "chat" || len(page.ClaimDetails) != 1 {
		t.Fatalf("guide provenance: %v", e)
	}
	updated, e := b.KnowledgeEdit(appwire.KnowledgeMutation{ID: page.ID, Revision: page.Revision, Markdown: "## Ports\n\nUse port 9443"})
	if e != nil || updated.Revision == page.Revision {
		t.Fatalf("edit revision: %v", e)
	}
	terminal, e := v.Read(page.ID)
	if e != nil || knowledge.PageMarkdown(terminal) != "## Ports\n\nUse port 9443" {
		t.Fatalf("desk edit is not in terminal vault: %v", e)
	}
	if _, e = b.KnowledgeEdit(appwire.KnowledgeMutation{ID: page.ID, Revision: page.Revision, Markdown: "stale edit"}); e == nil {
		t.Fatal("stale edit overwrote human text")
	}
	if e = b.KnowledgeDelete(appwire.KnowledgeMutation{ID: page.ID, Revision: page.Revision}); e == nil {
		t.Fatal("stale delete removed current page")
	}
	renamed, e := b.KnowledgeRename(appwire.KnowledgeRename{ID: page.ID, Revision: updated.Revision, Title: "Connections"})
	if e != nil || renamed.Revision == updated.Revision {
		t.Fatalf("rename revision: %v", e)
	}
	terminal, e = v.Read(page.ID)
	if e != nil || terminal.Title != "Connections" || knowledge.PageMarkdown(terminal) != "## Ports\n\nUse port 9443" {
		t.Fatal("rename did not reach the shared vault or erased the body edit")
	}
	hits, e := b.KnowledgeSearch("9443", 10)
	if e != nil || len(hits) != 1 || hits[0].ID != page.ID {
		t.Fatalf("current human words not searchable: %v", e)
	}
}

func TestLibraryChoiceOpensItsGuideFromInboxAndClosesEverywhere(t *testing.T) {
	profile := t.TempDir()
	v := knowledge.Open(profile)
	fixture, err := os.ReadFile("../../internal/knowledge/testdata/library-conflict.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), fixture, 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	b := &appBackend{profileDir: profile, state: &appState{path: filepath.Join(profile, "app", "state.json")}, now: func() time.Time { return now }}
	b.emit = b.newAppInbox(newAppRecorder())
	rows, counts, err := b.ListInbox(appwire.InboxWaiting, "")
	if err != nil || len(rows) != 1 || counts.Waiting != 1 {
		t.Fatalf("Library choice missing from waiting: %d, %v", len(rows), err)
	}
	target, _, err := b.OpenInbox(rows[0].ID)
	if err != nil || target != "library:relay" {
		t.Fatalf("choice opened a made-up agent: %q, %v", target, err)
	}
	if err = b.LaterInbox(rows[0].ID, true); err != nil {
		t.Fatal(err)
	}
	later, _, err := b.ListInbox(appwire.InboxLater, "")
	if err != nil || len(later) != 1 {
		t.Fatal("Later lost the Library choice")
	}
	page, err := b.KnowledgeRead("relay")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.KnowledgeSettle(appwire.KnowledgeSettlement{ID: "relay", Revision: page.Revision, Conflict: page.Conflicts[0].ID, Keep: "new"}); err != nil {
		t.Fatal(err)
	}
	_, counts, err = b.ListInbox(appwire.InboxWaiting, "")
	if err != nil || counts.Waiting != 0 || counts.Later != 0 {
		t.Fatal("settled choice still waits in Inbox")
	}
	page, err = b.KnowledgeRead("relay")
	if err != nil || len(page.Resolutions) != 1 || !strings.Contains(knowledge.PageMarkdown(page.Page), "8443") {
		t.Fatal("the guide did not retain the chosen account")
	}
}

func TestLibraryModelSettingUsesTheSameProfileRowAsTheTerminal(t *testing.T) {
	profile := t.TempDir()
	b := &appBackend{profileDir: profile}
	model := "deepseek/deepseek-v4.1-flash"
	if err := b.applyExtra(appwire.SettingsPatch{KnowledgeModel: &model}, profile); err != nil {
		t.Fatal(err)
	}
	if got := config.KnowledgeModelAt(profile, "chosen/model"); got != model {
		t.Fatalf("terminal reads %q", got)
	}
	var shown appwire.Settings
	settingsExtra(&shown, appStateFile{}, profile)
	if shown.KnowledgeModel != model {
		t.Fatal("Settings lost the saved knowledge model")
	}
	empty := ""
	if err := b.applyExtra(appwire.SettingsPatch{KnowledgeModel: &empty}, profile); err != nil {
		t.Fatal(err)
	}
	if got := config.KnowledgeModelAt(profile, "chosen/model"); got != "chosen/model" {
		t.Fatalf("clearing selected %q, want the chosen model", got)
	}
}

func TestLibraryLaterSurvivesRestartWhileLearningIsPaused(t *testing.T) {
	profile := t.TempDir()
	v := knowledge.Open(profile)
	raw, err := os.ReadFile("../../internal/knowledge/testdata/library-conflict.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.WriteMemoryEnabled(profile, false); err != nil {
		t.Fatal(err)
	}
	backend := func() *appBackend {
		b := &appBackend{profileDir: profile, now: func() time.Time { return time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC) }}
		b.state = &appState{path: filepath.Join(profile, "app", "state.json")}
		b.emit = b.newAppInbox(newAppRecorder())
		return b
	}
	b := backend()
	rows, _, err := b.ListInbox(appwire.InboxWaiting, "")
	if err != nil || len(rows) != 1 {
		t.Fatal("paused learning hid an existing Library question")
	}
	if err := b.LaterInbox(rows[0].ID, true); err != nil {
		t.Fatal(err)
	}
	restarted := backend()
	later, counts, err := restarted.ListInbox(appwire.InboxLater, "")
	if err != nil || len(later) != 1 || counts.Waiting != 0 {
		t.Fatal("restart forgot the Library question in Later")
	}
	if err := restarted.LaterInbox(later[0].ID, false); err != nil {
		t.Fatal(err)
	}
	waiting, _, err := backend().ListInbox(appwire.InboxWaiting, "")
	if err != nil || len(waiting) != 1 {
		t.Fatal("bringing a Library question back was not saved")
	}
}

// F-20: "Add to Library" on a workstream file keeps the file's own words with no
// chat behind them, leads back to the file, and keeping it again is harmless.
func TestLibraryKeepsAWorkstreamFileAndLeadsBackToIt(t *testing.T) {
	profile := t.TempDir()
	v := knowledge.Open(profile)
	b := &appBackend{profileDir: profile, now: func() time.Time { return time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC) }}
	file := &appwire.KnowledgeFile{Workstream: "org:acme/ws-7", ID: "f-brief", Name: "Brief"}
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	before, _ := v.Status()
	if err := b.KnowledgeCapture(appwire.KnowledgeCapture{File: file, Text: "Ship on Fridays."}); err != nil {
		t.Fatalf("file form refused: %v", err)
	}
	b.now = func() time.Time { return time.Date(2026, 11, 16, 13, 0, 0, 0, time.UTC) }
	if err := b.KnowledgeCapture(appwire.KnowledgeCapture{File: file, Text: "Ship on Fridays."}); err != nil {
		t.Fatalf("keeping the same file twice failed: %v", err)
	}
	after, _ := v.Status()
	if after.Pending != before.Pending+1 {
		t.Fatalf("pending sources %d -> %d, want one new source", before.Pending, after.Pending)
	}
	if err := b.KnowledgeCapture(appwire.KnowledgeCapture{File: file, Text: "Ship on Thursdays."}); err != nil {
		t.Fatalf("an edited file was refused: %v", err)
	}
	if got, ok := workstreamFileSource("workstream-file:org:acme/ws-7/f-brief@00ff:span:24000"); !ok || got.Workstream != "org:acme/ws-7" || got.ID != "f-brief" {
		t.Fatalf("source id does not lead back to the file: %+v %v", got, ok)
	}
	if _, ok := workstreamFileSource("desk:abc"); ok {
		t.Fatal("a chat passage read as a file")
	}
	if err := b.KnowledgeCapture(appwire.KnowledgeCapture{File: &appwire.KnowledgeFile{Workstream: "ws", ID: "a/b"}, Text: "x"}); err == nil {
		t.Fatal("a file id with a slash was accepted")
	}
}

// Owner decision 5 (2026-11-17), E3 F4: Add to Library works with "Learn from
// chats and jobs" off. It was refused ("Build your Library first"), so the desk
// left the verb off every menu. Now the file is kept and written on its own,
// and the hello says so.
func TestLibraryKeepsAFileWithLearningOff(t *testing.T) {
	profile := t.TempDir()
	if err := config.WriteMemoryEnabled(profile, false); err != nil {
		t.Fatal(err)
	}
	var wrote []string
	was := writeKeptToLibrary
	writeKeptToLibrary = func(_ *appBackend, session string) { wrote = append(wrote, session) }
	t.Cleanup(func() { writeKeptToLibrary = was })
	b := &appBackend{profileDir: profile, now: func() time.Time { return time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC) }}
	file := &appwire.KnowledgeFile{Workstream: "ws-7", ID: "f-brief", Name: "Brief"}
	if err := b.KnowledgeCapture(appwire.KnowledgeCapture{File: file, Text: "Ship on Fridays."}); err != nil {
		t.Fatalf("Add to Library refused with learning off: %v", err)
	}
	if len(wrote) != 1 || wrote[0] != "workstream:ws-7" {
		t.Fatalf("the add was not written into the Library: %v", wrote)
	}
	status, err := knowledge.Open(profile).Status()
	if err != nil || status.Pending != 1 || status.Enabled {
		t.Fatalf("kept %d pending (enabled %v, %v); want the one add, learning still off", status.Pending, status.Enabled, err)
	}
}

func TestLibrarySearchFindsKeptFileBeforeLearning(t *testing.T) {
	profile := t.TempDir()
	if err := config.WriteMemoryEnabled(profile, false); err != nil {
		t.Fatal(err)
	}
	previous := writeKeptToLibrary
	writeKeptToLibrary = func(*appBackend, string) {}
	t.Cleanup(func() { writeKeptToLibrary = previous })
	b := &appBackend{profileDir: profile}
	file := &appwire.KnowledgeFile{Workstream: "ws-7", ID: "f-brief", Name: "Brief"}
	for _, text := range []string{"Earlier launch plan", "Launch plan\n" + strings.Repeat(" ", 24000) + "Release QUASAR"} {
		if err := b.KnowledgeCapture(appwire.KnowledgeCapture{File: file, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	hits, err := b.KnowledgeSearchFiles("quasar", 30)
	if err != nil || len(hits) != 1 || hits[0].File == nil || hits[0].File.ID != file.ID || hits[0].File.Workstream != file.Workstream || !strings.Contains(hits[0].Snippet, "QUASAR") {
		t.Fatalf("saved file search = %+v, %v", hits, err)
	}
	hits, err = (&appBackend{profileDir: t.TempDir()}).KnowledgeSearchFiles("quasar", 30)
	if err != nil || len(hits) != 0 {
		t.Fatalf("different profile's file search = %+v, %v", hits, err)
	}
}

func TestEditThenAcceptSavesTheWordsAndAcceptsThePage(t *testing.T) {
	profile := t.TempDir()
	v := knowledge.Open(profile)
	fixture := `{"relations":[],"sources":{"s":{"id":"s","session":"chat","text":"Use port 8443","role":"user","ts":"2026-11-01T12:00:00Z"}},"claims":[{"id":"claim","text":"Use port 8443","scope":"codeaf","kind":"fact","status":"active","evidence":[{"source":"s","quote":"Use port 8443"}]}],"notes":[{"id":"relay","title":"Relay","kind":"subject","scope":"codeaf","folder":["codeaf","Engine"],"claims":["claim"],"sections":[{"heading":"Ports","paragraphs":[{"text":"Use port 8443","claims":["claim"],"evidence":[{"source":"s","quote":"Use port 8443"}],"inline_links":[]}]}],"links":[]}]}`
	if e := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(fixture), 0600); e != nil {
		t.Fatal(e)
	}
	b := &appBackend{profileDir: profile}
	page, err := b.KnowledgeRead("relay")
	if err != nil {
		t.Fatal(err)
	}
	got, err := b.KnowledgeEdit(appwire.KnowledgeMutation{ID: "relay", Revision: page.Revision, Markdown: "## Ports\n\nUse port 9443\n", Accept: true})
	if err != nil {
		t.Fatal(err)
	}
	after, err := b.KnowledgeRead("relay")
	if err != nil || after.Revision != got.Revision || !strings.Contains(knowledge.PageMarkdown(after.Page), "9443") {
		t.Fatalf("after: %+v %v", got, err)
	}
	if got.Accepted != (after.Review != nil && after.Review.Decision == knowledge.ReviewAccepted) {
		t.Fatalf("accepted %v but review %+v", got.Accepted, after.Review)
	}
}

func TestKeepInLibraryFilesOnlyTheSelectedProjectPassage(t *testing.T) {
	d := newUnreadDisk(t)
	d.backend.profileDir = t.TempDir()
	if err := config.WriteMemoryEnabled(d.backend.profileDir, false); err != nil {
		t.Fatal(err)
	}
	const project = "ws_cedar"
	const selected = "Publish releases on Thursdays."
	if _, err := d.backend.SetAgentWorkstream(d.id, project); err != nil {
		t.Fatal(err)
	}
	journal := `{"type":"message","role":"user","content":"Explain our release rule.","timestamp":"2026-11-16T12:00:00Z"}` + "\n" +
		`{"type":"message","role":"assistant","content":"Publish releases on Thursdays. Keep this extra sentence in the chat.","timestamp":"2026-11-16T12:00:01Z"}` + "\n"
	if err := os.WriteFile(filepath.Join(d.dir, "transcript.jsonl"), []byte(journal), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, _, err := d.backend.Entries(d.id, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	var answer string
	for _, entry := range entries {
		if entry.Kind == appwire.EntryAnswer {
			answer = entry.ID
		}
	}
	if answer == "" {
		t.Fatal("saved answer missing")
	}
	capture := appwire.KnowledgeCapture{Chat: d.id, Message: answer, Text: selected}
	for range 2 {
		if err := d.backend.KnowledgeCapture(capture); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := d.backend.KnowledgeSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Collections) != 1 || snapshot.Collections[0].ProjectID != project || snapshot.Collections[0].ProjectSpace != "personal" ||
		len(snapshot.Pages) != 1 || snapshot.Pages[0].Collection != snapshot.Collections[0].ID || snapshot.Pending != 0 {
		t.Fatalf("expected one project collection and one kept page, got %+v / %+v (pending %d)", snapshot.Collections, snapshot.Pages, snapshot.Pending)
	}
	page, err := d.backend.KnowledgeRead(snapshot.Pages[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if page.EditableMarkdown != selected || len(page.Evidence) != 1 || page.Evidence[0].Quote != selected {
		t.Fatalf("page does not preserve the selected evidence: %+v", page)
	}
	location, err := d.backend.KnowledgeSource(page.ID, page.Evidence[0].Source)
	if err != nil || location.Chat != d.id || location.Message != answer {
		t.Fatalf("source should lead back to the saved answer: %+v, %v", location, err)
	}
}
