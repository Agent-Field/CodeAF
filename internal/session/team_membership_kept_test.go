package session

// A MANAGER KEPT OFF THIS COMPUTER ADDS ONLY WHAT IS KEPT OFF IT (review of
// 2026-12-21, team_membership.go): its team_add listing names ids and titles
// and never a path, its query reads titles alone, and it lists and adds only
// saved conversations kept off this computer. One that can use this computer,
// or whose mark cannot be read, is refused, by id or by path; the person adds
// it in the app.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/teams"
)

// savedConversation writes a saved conversation in project under the places
// root, as team_add's listing reads one, and answers its id and journal.
func savedConversation(t *testing.T, project, title, workspace string) (string, string) {
	t.Helper()
	id := teams.NewID()
	dir := filepath.Join(PlacesRoot(), project, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, placeTranscript)
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := SaveMeta(dir, Meta{ID: id, Title: title, Workspace: workspace, Created: now, LastUserAt: now}); err != nil {
		t.Fatal(err)
	}
	return id, path
}

func TestAManagerKeptOffThisComputerAddsOnlyAConversationKeptOffItAndListsNoPath(t *testing.T) {
	f := newTeamFixture(t, true)
	workspace := filepath.Join(t.TempDir(), "harbor-checkout")
	keptID, keptPath := savedConversation(t, "-kept-membership", "Planning notes kept off", workspace)
	codingID, codingPath := savedConversation(t, "-kept-membership", "Coding chat with the computer", workspace)
	unreadableID, _ := savedConversation(t, "-kept-membership", "Planning notes unreadable", workspace)
	idOf := func(m teams.Member) string { return filepath.Base(filepath.Dir(m.File)) }
	manager := teamAgent(t, f, f.manager, nil, func(c *Config) {
		c.OffComputer = true
		c.ReachesComputer = func(m teams.Member) (bool, error) {
			if idOf(m) == unreadableID {
				return false, errors.New("the app's state file could not be read")
			}
			return idOf(m) != keptID, nil
		}
	})
	manager.teamBoundary()
	add := func(args string) (string, bool) {
		t.Helper()
		said, failed, err := manager.teamAddTool(context.Background(), json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		return said, failed
	}
	members := func() int {
		t.Helper()
		file, err := teams.Load(f.profile)
		if err != nil {
			t.Fatal(err)
		}
		team, _ := file.Team(f.teamID)
		return len(team.Members)
	}

	listing, failed := add(`{}`)
	if failed || !strings.Contains(listing, keptID) || !strings.Contains(listing, "Planning notes kept off") {
		t.Fatalf("the listing lacks the kept conversation: %q", listing)
	}
	for _, leak := range []string{codingID, "Coding chat", unreadableID, PlacesRoot(), placeTranscript, workspace, "harbor-checkout"} {
		if strings.Contains(listing, leak) {
			t.Errorf("the listing says %q:\n%s", leak, listing)
		}
	}
	if found, _ := add(`{"query":"harbor-checkout"}`); strings.Contains(found, keptID) {
		t.Errorf("the query read the workspace's path: %q", found)
	}

	before := members()
	for _, args := range []string{
		`{"conversation":"` + codingID + `"}`,
		`{"conversation":` + jsonWord(codingPath) + `}`,
		`{"conversation":"` + unreadableID + `"}`,
		`{"conversation":` + jsonWord(keptPath) + `}`,
	} {
		if said, failed := add(args); !failed || said != teamAddKeptRefusal {
			t.Errorf("%s was answered %q (failed %v)", args, said, failed)
		}
	}
	if members() != before {
		t.Fatal("a refused add changed the crew")
	}
	if said, failed := add(`{"conversation":"` + keptID + `"}`); failed || !strings.Contains(said, "Added") || members() != before+1 {
		t.Fatalf("the kept conversation was not added: %q", said)
	}

	tool := beltTool(t, manager, teamAddToolName)
	if text := tool.Description + string(tool.Schema); strings.Contains(text, "path") || strings.Contains(text, "workspace") {
		t.Errorf("a kept manager's team_add still offers paths: %s", text)
	}
	manager.mu.Lock()
	role := manager.teamRoleText
	manager.mu.Unlock()
	if !strings.Contains(role, "one that can use it joins only when the person adds it in the app") {
		t.Errorf("a kept manager is not told who adds a conversation that can use this computer:\n%s", role)
	}
}

func TestAManagerWithThisComputerStillListsAndAddsEverySavedConversation(t *testing.T) {
	f := newTeamFixture(t, true)
	codingID, codingPath := savedConversation(t, "-kept-membership", "Coding chat for an ordinary manager", t.TempDir())
	manager := teamAgent(t, f, f.manager, nil, nil)
	manager.teamBoundary()
	listing, failed, err := manager.teamAddTool(context.Background(), json.RawMessage(`{}`))
	if failed || err != nil || !strings.Contains(listing, codingID) || !strings.Contains(listing, placeTranscript) {
		t.Fatalf("the ordinary listing = %q", listing)
	}
	if said, failed, err := manager.teamAddTool(context.Background(), json.RawMessage(`{"conversation":`+jsonWord(codingPath)+`}`)); failed || err != nil {
		t.Fatalf("the ordinary add = %q", said)
	}
}

// jsonWord is s as a JSON string, for a path in a call's arguments.
func jsonWord(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
