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

// A Morning brief's second run reports what changed since the last brief it
// actually finished, and its first run is grounded in current work alone.
func TestMorningBriefSecondRunComparesWithLastSnapshot(t *testing.T) {
	path := briefDeskFixture(t)
	stamp := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	seedMorningBriefTaskState(t, path, "the-project", "a", "cobalt release complete", "done", stamp)
	seedMorningBriefTaskState(t, path, "the-project", "b", "draft the pricing page", "doing", stamp)
	seedMorningBriefTaskState(t, path, "the-project", "gone", "retire the old onboarding", "todo", stamp)
	item := automation.Automation{Workstream: "the-project", Action: automation.Action{Do: automation.MorningBriefStarter}}
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

	first, snap, err := readOnlyAutomationBrief(t.Context(), item, now)
	if err != nil {
		t.Fatal(err)
	}
	if snap == nil || len(snap.Tasks) != 3 {
		t.Fatalf("the first brief should capture the project's tasks: %+v", snap)
	}
	if strings.Contains(first, "changed since your last brief") || !strings.Contains(first, "cobalt release complete") {
		t.Fatalf("the first brief must describe current work, not a comparison: %s", first)
	}
	if err := saveMorningBriefSnapshot(*snap); err != nil {
		t.Fatal(err)
	}

	// Since the brief: the pricing page finished, a task arrived, one was deleted.
	setMorningBriefTaskState(t, path, "the-project", "b", "draft the pricing page", "done", stamp.Add(time.Hour))
	seedMorningBriefTaskState(t, path, "the-project", "c", "ship the rollout notes", "todo", stamp.Add(time.Hour))
	deleteMorningBriefTask(t, path, "the-project", "gone")

	second, _, err := readOnlyAutomationBrief(t.Context(), item, now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"What changed since your last brief",
		`Finished: "draft the pricing page"`,
		`Added: "ship the rollout notes"`,
		`No longer recorded: "retire the old onboarding"`,
	} {
		if !strings.Contains(second, want) {
			t.Fatalf("the second brief does not say %q:\n%s", want, second)
		}
	}
	if strings.Contains(second, `Finished: "cobalt release complete"`) {
		t.Fatalf("a task that was already done is not a change:\n%s", second)
	}
}

func seedMorningBriefTaskState(t *testing.T, path, project, id, title, state string, stamp time.Time) {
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
	doc, err := json.Marshal(map[string]string{"id": id, "ws": project, "title": title, "state": state, "updated_at": stamp.UTC().Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO workstreams VALUES(?)", project); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT OR REPLACE INTO workstream_tasks VALUES(?, ?, 1, ?, 1)", project, id, string(doc)); err != nil {
		t.Fatal(err)
	}
}

func setMorningBriefTaskState(t *testing.T, path, project, id, title, state string, stamp time.Time) {
	t.Helper()
	seedMorningBriefTaskState(t, path, project, id, title, state, stamp)
}

func deleteMorningBriefTask(t *testing.T, path, project, id string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO workstream_task_deletions VALUES(?, ?)", project, id); err != nil {
		t.Fatal(err)
	}
}

// A snapshot belongs to a brief that finished: a later run that fails leaves
// the previous one in place, so the next brief compares with the last brief the
// person got rather than with a run that said nothing.
func TestMorningBriefKeepsSnapshotOnlyAfterASuccessfulRun(t *testing.T) {
	path := briefDeskFixture(t)
	stamp := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	seedMorningBriefTaskState(t, path, "the-project", "a", "cobalt release complete", "done", stamp)
	store := automationStoreFor(t)
	item, err := store.Create(automation.Automation{
		Title: "Morning brief", Workspace: t.TempDir(), Workstream: "the-project", CreatedBy: automation.PersonCreator(), AnswersIn: automation.ScopeNotHere,
		Status: automation.StatusProposed, Schedule: automation.Schedule{Every: "1d"},
		Action: automation.Action{Do: automation.MorningBriefStarter},
	})
	if err != nil {
		t.Fatal(err)
	}
	if item, err = store.Ratify(item.ID); err != nil {
		t.Fatal(err)
	}
	runner := NewAutomationRunner(func(workspace string) (Config, error) {
		return Config{Workspace: workspace, Model: "test/model", System: "SYSTEM", ApprovalPosture: "ask"}, nil
	}, store.Root()).(*automationRunner)
	calls := 0
	runner.child = func(cfg Config) (*Agent, error) {
		calls++
		if calls > 1 {
			return newAgent(cfg, &scriptedCompleter{steps: []step{func(context.Context, []ai.Message) (*ai.Response, error) {
				return nil, fmt.Errorf("the provider went away")
			}}})
		}
		return newAgent(cfg, &scriptedCompleter{steps: []step{finalText("The cobalt release is complete.")}})
	}
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	first, err := runner.Work(t.Context(), item, automation.Run{ID: 1, AutomationID: item.ID, Started: now, Due: now}, "")
	if err != nil || first.Outcome != automation.OutcomeDone {
		t.Fatalf("first brief: %+v %v", first, err)
	}
	if loadMorningBriefSnapshot("the-project") == nil {
		t.Fatal("a finished brief did not keep its snapshot")
	}
	seedMorningBriefTaskState(t, path, "the-project", "c", "ship the rollout notes", "todo", stamp.Add(time.Hour))
	if _, err := runner.Work(t.Context(), item, automation.Run{ID: 2, AutomationID: item.ID, Started: now.Add(24 * time.Hour), Due: now.Add(24 * time.Hour)}, ""); err == nil {
		t.Fatal("a run whose model went away should fail")
	}
	snap := loadMorningBriefSnapshot("the-project")
	if snap == nil {
		t.Fatal("the previous snapshot was lost")
	}
	if _, ok := snap.Tasks["c"]; ok {
		t.Fatal("a run that said nothing replaced the last finished brief's snapshot")
	}
}

func TestMorningBriefOlderTaskDoesNotDisappearWhenNewWorkArrives(t *testing.T) {
	path := briefDeskFixture(t)
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	seedMorningBriefTaskState(t, path, "the-project", "old", "oldest open task", "todo", now.Add(-time.Hour))
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		WITH RECURSIVE ids(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM ids WHERE n<499)
		INSERT INTO workstream_tasks
		SELECT 'the-project', 't' || n, 1,
			json_object('title', 'Regular task ' || n, 'state', 'todo', 'updated_at', '2026-12-02T09:00:00Z'), 1
		FROM ids
	`); err != nil {
		t.Fatal(err)
	}
	item := automation.Automation{Workstream: "the-project", Action: automation.Action{Do: automation.MorningBriefStarter}}
	_, snapshot, err := readOnlyAutomationBrief(t.Context(), item, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveMorningBriefSnapshot(*snapshot); err != nil {
		t.Fatal(err)
	}
	seedMorningBriefTaskState(t, path, "the-project", "new", "newest task", "todo", now.Add(time.Hour))
	second, _, err := readOnlyAutomationBrief(t.Context(), item, now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(second, `No longer recorded: "oldest open task"`) {
		t.Fatal("an unchanged task was reported missing when a new task took its spot")
	}
	if !strings.Contains(second, `Added: "newest task"`) {
		t.Fatal("the new task was not reported")
	}
}
