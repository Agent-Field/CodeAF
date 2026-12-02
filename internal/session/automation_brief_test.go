package session

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/automation"
)

func TestRatifiedMorningBriefCompletesWithAskAndNoTools(t *testing.T) {
	for _, status := range []automation.Status{automation.StatusActive, automation.StatusPaused, automation.StatusFinished} {
		t.Run(string(status), func(t *testing.T) { checkRatifiedMorningBrief(t, status) })
	}
}

func checkRatifiedMorningBrief(t *testing.T, status automation.Status) {
	store := automationStoreFor(t)
	item, err := store.Create(automation.Automation{
		Title: "Morning brief", Workspace: t.TempDir(), Workstream: "the-project", CreatedBy: automation.PersonCreator(), AnswersIn: automation.ScopeNotHere,
		Status: automation.StatusProposed, Schedule: automation.Schedule{Every: "1d"},
		Action: automation.Action{Do: automation.MorningBriefStarter},
	})
	if err != nil {
		t.Fatal(err)
	}
	item, err = store.Ratify(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if status != automation.StatusActive {
		item.Action = automation.Action{Do: "Summarize the recorded work."}
	}
	item, err = store.Update(item)
	if err != nil {
		t.Fatal(err)
	}
	if item.Action.MorningBriefProject != "the-project" {
		t.Fatal("editing the action removed the ratified project binding")
	}
	item.Status = status
	zone := time.Local
	var savedZone string
	var lookupErr error
	switch status {
	case automation.StatusActive:
		savedZone, lookupErr = "Asia/Kolkata", fmt.Errorf("factory unavailable")
	case automation.StatusPaused:
		savedZone = "Asia/Kolkata"
		zone, err = time.LoadLocation(savedZone)
		if err != nil {
			t.Fatal(err)
		}
	}
	lookups := 0
	runner := NewAutomationRunner(func(workspace string) (Config, error) {
		return Config{Workspace: workspace, Model: "test/model", System: "SYSTEM", ApprovalPosture: "ask",
			BriefTimeZone: func(context.Context) (string, error) {
				lookups++
				return savedZone, lookupErr
			}}, nil
	}, store.Root()).(*automationRunner)
	// Construct the two dates in the viewer's zone before storing the task in UTC.
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, zone)
	stamp := time.Date(2026, 12, 1, 15, 30, 0, 0, zone)
	const wantTime = "yesterday 3:30 PM"
	path := briefDeskFixture(t)
	seedMorningBriefTask(t, path, "the-project", "0123456789abcdef", "cobalt release complete", stamp)
	seedMorningBriefTask(t, path, "another-project", "1123456789abcdef", "outside scope secret")
	seedMorningBriefTask(t, path, "the-project", "deleted", "discarded task title")
	seedMorningBriefTask(t, path, "the-project", "job:42", "stale Factory overlay")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO workstream_task_deletions VALUES('the-project','deleted')"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	var tools []string
	runner.child = func(cfg Config) (*Agent, error) {
		agent, err := newAgent(cfg, &scriptedCompleter{steps: []step{func(ctx context.Context, messages []ai.Message) (*ai.Response, error) {
			prompt := fmt.Sprint(messages)
			if strings.Contains(prompt, "prior brief baseline") || strings.Contains(prompt, "since the last brief") || !strings.Contains(prompt, "what is up next") {
				return nil, fmt.Errorf("first run must ask for a brief of current work")
			}
			if !strings.Contains(prompt, "cobalt release complete") || strings.Contains(prompt, "outside scope secret") ||
				strings.Contains(prompt, "discarded task title") || strings.Contains(prompt, "stale Factory overlay") {
				return nil, fmt.Errorf("brief did not contain exactly the scoped project fixture")
			}
			if !strings.Contains(prompt, wantTime) || strings.Contains(prompt, "2026-12-01") {
				t.Errorf("brief should receive %q without a raw timestamp", wantTime)
			}
			return finalText("The cobalt release is complete.")(ctx, messages)
		}}})
		if err == nil {
			tools = automationBelt(agent)
		}
		return agent, err
	}
	result, err := runner.Work(t.Context(), item, automation.Run{ID: 1, AutomationID: item.ID, Started: now, Due: now.AddDate(0, 0, -1)}, "")
	if err != nil {
		t.Fatal(err)
	}
	if lookups != 1 {
		t.Fatalf("expected one fresh profile lookup, got %d", lookups)
	}
	if result.Outcome != automation.OutcomeDone || !strings.Contains(result.Detail, "cobalt release is complete") || len(tools) != 0 {
		t.Fatalf("read-only brief did not finish with an empty tool belt: result=%+v tools=%v", result, tools)
	}
}

// Use the Desk app-data layout on Linux, including the profile hash.
func briefDeskFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CODEAF_HOME", root)
	if runtime.GOOS != "linux" {
		path := filepath.Join(t.TempDir(), "workstreams.db")
		t.Setenv("WORKAF_WORKSTREAMS_DB", path)
		return path
	}
	t.Setenv("WORKAF_WORKSTREAMS_DB", "")
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	key := sha256.Sum256([]byte(real))
	dir := filepath.Join(data, "ai.agentfield.workaf", "workstreams", fmt.Sprintf("%x", key[:8]))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "workstreams.db")
}

func seedMorningBriefTask(t *testing.T, path, project, id, title string, updatedAt ...time.Time) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS workstreams (id TEXT PRIMARY KEY);
		CREATE TABLE IF NOT EXISTS workstream_states (workstream_id TEXT PRIMARY KEY, deleted_at INTEGER);
		CREATE TABLE IF NOT EXISTS workstream_task_deletions (workstream_id TEXT, id TEXT);
		CREATE TABLE IF NOT EXISTS workstream_tasks (workstream_id TEXT, id TEXT, rev INTEGER, doc TEXT, created_at INTEGER);
	`); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if len(updatedAt) > 0 {
		stamp = updatedAt[0]
	}
	doc, err := json.Marshal(map[string]string{"id": id, "ws": project, "title": title, "state": "done", "updated_at": stamp.UTC().Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO workstreams VALUES(?)", project); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO workstream_tasks VALUES(?, ?, 1, ?, 1)", project, id, string(doc)); err != nil {
		t.Fatal(err)
	}
}

func TestMorningBriefYesterdayAcrossSkippedMidnight(t *testing.T) {
	zone, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 3, 15, 0, 30, 0, 0, zone)
	stamp := time.Date(2027, 3, 14, 12, 0, 0, 0, zone)
	if got := morningBriefTime(stamp, now); got != "yesterday 12:00 PM" {
		t.Fatalf("got %q", got)
	}
}
