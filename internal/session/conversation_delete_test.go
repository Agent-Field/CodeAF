package session

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/teams"
)

func deletionFixture(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	// Contract 6–7: release the fixture's cached databases before directory cleanup.
	t.Cleanup(teams.Close)
	root, _ = filepath.EvalSymlinks(root)
	profile := filepath.Join(root, "profile")
	dir := filepath.Join(root, "projects", "project", "conversation")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := SaveMeta(dir, Meta{ID: "conversation", Workspace: root}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, placeTranscript)
	if err := os.WriteFile(file, []byte("{\"type\":\"header\",\"version\":1,\"id\":\"conversation\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := teams.Save(profile, []teams.Team{{ID: "aaaaaaaaaaaa", Name: "team", Members: []teams.Member{{Key: file, File: file, Handle: "worker"}}}}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, "projects"), profile, file
}

func TestConversationDeleteStopsOwnerPreservesHistoryAndPreventsRecreation(t *testing.T) {
	root, profile, file := deletionFixture(t)
	if err := teams.AppendTraffic(profile, "aaaaaaaaaaaa", teams.Entry{Kind: teams.KindNote, From: "worker", To: teams.ToRoom, Text: "copied history"}); err != nil {
		t.Fatal(err)
	}
	journal, _, err := openSessionFile(file, root, "test/model", "conversation")
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	err = DeleteConversationUnder(root, profile, file, nil, func(got string) error { stopped = got == file; return journal.Close() })
	if err != nil {
		t.Fatal(err)
	}
	if !stopped {
		t.Fatal("owner was not stopped")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("transcript survived: %v", err)
	}
	f, _ := teams.Load(profile)
	if f.Teams[0].Holds(file) {
		t.Fatal("membership survived")
	}
	history, _ := teams.ReadTraffic(profile, "aaaaaaaaaaaa", "", 0)
	if len(history) != 1 || history[0].Text != "copied history" {
		t.Fatal("history was lost")
	}
	if _, _, err := openSessionFile(file, root, "test/model", "conversation"); err == nil {
		t.Fatal("stale tab recreated deleted transcript")
	}
}

func TestConversationDeleteRefusalPreservesTranscriptAndMemberships(t *testing.T) {
	root, profile, file := deletionFixture(t)
	if err := teams.Update(profile, func(f *teams.File) error { return f.SetManager("aaaaaaaaaaaa", file) }); err != nil {
		t.Fatal(err)
	}
	stopped := false
	if err := DeleteConversationUnder(root, profile, file, nil, func(string) error { stopped = true; return nil }); err == nil {
		t.Fatal("missing manager choice accepted")
	}
	if stopped {
		t.Fatal("refused deletion stopped the owner")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	// Failure before staging leaves the store intact.
	if err := os.Mkdir(file+".delete-pending", 0700); err != nil {
		t.Fatal(err)
	}
	if err := DeleteConversationUnder(root, profile, file, map[string]string{"aaaaaaaaaaaa": ""}, nil); err == nil {
		t.Fatal("unwritable staging accepted")
	}
	f, _ := teams.Load(profile)
	if !f.Teams[0].Holds(file) || f.Teams[0].Closed() {
		t.Fatal("filesystem refusal mutated teams")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(file), conversationDeletedFile)); !os.IsNotExist(err) {
		t.Fatal("refusal retained tombstone")
	}
}

func TestConversationDeleteSerializesConcurrentCallersAndRetainsTombstone(t *testing.T) {
	root, profile, file := deletionFixture(t)
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- DeleteConversationUnder(root, profile, file, nil, func(string) error { close(entered); <-release; return nil })
	}()
	<-entered
	if err := DeleteConversationUnder(root, profile, file, nil, nil); err == nil {
		t.Fatal("parallel deletion accepted")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(file), conversationDeletedFile)); err != nil {
		t.Fatal("second caller removed tombstone")
	}
}

func TestConversationDeleteRemovesJournalFileSymlinkMemberships(t *testing.T) {
	root, profile, file := deletionFixture(t)
	aliasDir := filepath.Join(root, "alias")
	if err := os.Mkdir(aliasDir, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(aliasDir, placeTranscript)
	if err := os.Symlink(file, alias); err != nil {
		t.Fatal(err)
	}
	if err := teams.Update(profile, func(f *teams.File) error { return f.AddMember("aaaaaaaaaaaa", teams.Member{Key: alias, File: alias}) }); err != nil {
		t.Fatal(err)
	}
	if err := DeleteConversationUnder(root, profile, file, nil, nil); err != nil {
		t.Fatal(err)
	}
	f, _ := teams.Load(profile)
	if len(f.Teams[0].Members) != 0 {
		t.Fatalf("symlink membership survived: %+v", f.Teams[0].Members)
	}
}

func TestConversationDeleteFreshManagerScopeIsRecheckedBeforeStopping(t *testing.T) {
	root, profile, file := deletionFixture(t)
	if err := teams.Update(profile, func(f *teams.File) error {
		if err := f.SetManager("aaaaaaaaaaaa", file); err != nil {
			return err
		}
		f.Teams = append(f.Teams, teams.Team{ID: "bbbbbbbbbbbb", Name: "new child", Parent: "aaaaaaaaaaaa"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stopped := false
	err := DeleteConversationUnder(root, profile, file, map[string]string{"aaaaaaaaaaaa": ""}, func(string) error { stopped = true; return errors.New("should not stop") }, map[string][]string{"aaaaaaaaaaaa": {"aaaaaaaaaaaa"}})
	if err == nil || stopped {
		t.Fatal("changed tree was not refused before stopping")
	}
	if _, err = os.Stat(file); err != nil {
		t.Fatal(err)
	}
}

func TestConversationDeleteStaleOwnerRequestIsDiscarded(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, conversationDeleteRequest)
	if err := os.WriteFile(path, []byte(time.Now().Add(-2*time.Minute).UTC().Format(time.RFC3339Nano)), 0600); err != nil {
		t.Fatal(err)
	}
	a := &Agent{config: Config{Place: Place{Dir: dir}}}
	a.drainConversationDeletion()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("stale request was kept")
	}
}

func TestConversationDeleteManagerRequiresPriorAssignment(t *testing.T) {
	root, profile, file := deletionFixture(t)
	if err := teams.Update(profile, func(f *teams.File) error {
		if err := f.AddMember("aaaaaaaaaaaa", teams.Member{Key: "replacement", Handle: "next"}); err != nil {
			return err
		}
		return f.SetManager("aaaaaaaaaaaa", file)
	}); err != nil {
		t.Fatal(err)
	}
	for _, replacement := range []string{"", "replacement"} {
		stopped := false
		if err := DeleteConversationUnder(root, profile, file, map[string]string{"aaaaaaaaaaaa": replacement}, func(string) error { stopped = true; return nil }); err == nil || stopped {
			t.Fatalf("legacy manager choice stopped owner: %v", err)
		}
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
	}
	if err := teams.Update(profile, func(f *teams.File) error { return f.SetManager("aaaaaaaaaaaa", "replacement") }); err != nil {
		t.Fatal(err)
	}
	if err := DeleteConversationUnder(root, profile, file, nil, nil); err != nil {
		t.Fatal(err)
	}
	f, _ := teams.Load(profile)
	if f.Teams[0].Manager != "replacement" || f.Teams[0].Closed() || f.Teams[0].Holds(file) {
		t.Fatalf("wrong result: %+v", f.Teams[0])
	}
}

func TestConversationDeleteRetryPreservesCapturedManagerAliases(t *testing.T) {
	root, profile, file := deletionFixture(t)
	alias := filepath.Join(root, "different-journal-name.jsonl")
	if err := os.Symlink(file, alias); err != nil {
		t.Fatal(err)
	}
	if err := teams.Update(profile, func(f *teams.File) error {
		if err := f.AddMember("aaaaaaaaaaaa", teams.Member{Key: alias, File: alias, Handle: "alias"}); err != nil {
			return err
		}
		return f.SetManager("aaaaaaaaaaaa", alias)
	}); err != nil {
		t.Fatal(err)
	}
	f, err := teams.Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	if err = saveConversationTaskCleanup(file, nil, deletedMemberAliases(f, file)); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(filepath.Dir(file), conversationDeletedFile), []byte("deleted"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(file, file+".delete-pending"); err != nil {
		t.Fatal(err)
	}
	if err = DeleteConversationUnder(root, profile, file, map[string]string{"aaaaaaaaaaaa": ""}, nil); err == nil {
		t.Fatal("retry bypassed manager refusal")
	}
	if err = teams.Update(profile, func(f *teams.File) error { return f.SetManager("aaaaaaaaaaaa", "replacement") }); err != nil {
		t.Fatal(err)
	}
	if err = DeleteConversationUnder(root, profile, file, nil, nil); err != nil {
		t.Fatal(err)
	}
	f, err = teams.Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	if f.Teams[0].Closed() || f.Teams[0].Manager != "replacement" || f.Teams[0].Holds(alias) || f.Teams[0].Holds(file) {
		t.Fatalf("alias survived retry: %+v", f.Teams[0])
	}
}

func TestConversationDeleteOptionalGlobalManagerKeepsTeamsAndAllowsRecreation(t *testing.T) {
	root, profile, file := deletionFixture(t)
	var global string
	if err := teams.Update(profile, func(f *teams.File) error {
		global = f.MakeRoot(time.Now())
		if err := f.AddMember("aaaaaaaaaaaa", teams.Member{Key: "ordinary-manager", File: "/ordinary/transcript.jsonl", Handle: "ordinary"}); err != nil {
			return err
		}
		if err := f.SetManager("aaaaaaaaaaaa", "ordinary-manager"); err != nil {
			return err
		}
		if err := f.AddMember(global, teams.Member{Key: file, File: file, Handle: "global"}); err != nil {
			return err
		}
		return f.SetManager(global, file)
	}); err != nil {
		t.Fatal(err)
	}
	stopped := false
	if err := DeleteConversationUnder(root, profile, file, map[string]string{global: ""}, func(string) error { stopped = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if !stopped {
		t.Fatal("global manager owner not stopped")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("global transcript survived")
	}
	f, err := teams.Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := f.Root()
	if !ok || r.Manager != "" || r.Holds(file) {
		t.Fatal("root did not survive without deleted manager")
	}
	ordinary, ok := f.Team("aaaaaaaaaaaa")
	if !ok || ordinary.Closed() || ordinary.Manager != "ordinary-manager" || ordinary.Parent != global {
		t.Fatal("ordinary team changed")
	}
	if err := teams.Update(profile, func(f *teams.File) error {
		if id := f.MakeRoot(time.Now()); id != global {
			t.Fatal("recreation replaced root")
		}
		if err := f.AddMember(global, teams.Member{Key: "new-global", File: "/new-global/transcript.jsonl", Handle: "new-global"}); err != nil {
			return err
		}
		return f.SetManager(global, "new-global")
	}); err != nil {
		t.Fatal(err)
	}
	f, err = teams.Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	r, _ = f.Root()
	if home, ok := f.Home("ordinary-manager"); !ok || home.Manager != "new-global" {
		t.Fatal("current top-level manager did not report to the recreated global manager")
	}
	if r.Manager != "new-global" || len(f.TopManagers()) != 1 {
		t.Fatal("new global manager did not recover current reports")
	}
}

// A cell's journal and tombstone live together, one level below the session
// identity. An unrelated transcript at the top level must not be admitted.
func TestConversationDeleteCellLayout(t *testing.T) {
	for _, recoverPending := range []bool{false, true} {
		root, profile, legacy := deletionFixture(t)
		dir := filepath.Dir(legacy)
		if err := os.Mkdir(filepath.Join(dir, cellStateDir), 0700); err != nil {
			t.Fatal(err)
		}
		if err := SaveMeta(dir, Meta{ID: filepath.Base(dir), Workspace: root}); err != nil {
			t.Fatal(err)
		}
		cell := Place{Dir: dir}
		file := cell.Transcript()
		if err := os.WriteFile(file, []byte("journal"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := DeleteConversationUnder(root, profile, legacy, nil, nil); err == nil {
			t.Fatal("admitted a shadow transcript outside the cell")
		}
		if recoverPending {
			if err := saveConversationTaskCleanup(file, nil); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(filepath.Dir(file), conversationDeletedFile), nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(file, file+".delete-pending"); err != nil {
				t.Fatal(err)
			}
			if row, ok := readSessionRow(dir, cell.ID(), time.Now()); !ok || !row.DeletionPending {
				t.Fatal("cell deletion retry disappeared")
			}
			if err := RecoverConversationDeletions(root, profile); err != nil {
				t.Fatal(err)
			}
		} else if err := DeleteConversationUnder(root, profile, file, nil, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(legacy); err != nil {
			t.Fatalf("shadow transcript changed: %v", err)
		}
		for _, path := range []string{file, file + ".delete-pending", filepath.Join(filepath.Dir(file), conversationTaskCleanupFile)} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("deletion incomplete: %s", path)
			}
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(file), conversationDeletedFile)); err != nil {
			t.Fatalf("missing tombstone: %v", err)
		}
		if _, ok := readSessionRow(dir, cell.ID(), time.Now()); ok {
			t.Fatal("deleted cell visible in session history")
		}
	}
}

func TestConversationDeleteAcknowledgementRequiresCompleteCleanup(t *testing.T) {
	root, profile, file := deletionFixture(t)
	if ConversationDeletionComplete(file, "conversation") {
		t.Fatal("live conversation")
	}
	if err := DeleteConversationUnder(root, profile, file, nil, nil); err != nil {
		t.Fatal(err)
	}
	if !ConversationDeletionComplete(file, "conversation") || ConversationDeletionComplete(file, "other") {
		t.Fatal("wrong deletion identity")
	}
	for _, path := range []string{file, file + ".delete-pending", filepath.Join(filepath.Dir(file), conversationTaskCleanupFile)} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if ConversationDeletionComplete(file, "conversation") {
			t.Fatal("pending deletion acknowledged")
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}
