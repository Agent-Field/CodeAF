package identity_test

import (
	"context"
	"database/sql"
	"github.com/Agent-Field/codeaf/internal/config"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	afistore "github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/identity"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/sqliteuri"
	"github.com/Agent-Field/codeaf/internal/store"
)

func TestQARealStartupCredentialDigestsCanJoin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEAF_HOME", home)
	t.Setenv("CODEAF_PROFILE_DIR", "")
	if _, err := identity.EnsureSolo(home); err != nil {
		t.Fatal(err)
	}
	credentials := config.NewAppCredentials()
	defer config.UseAppCredentials(credentials)()
	credentials.Set("aiand", "FAKE-startup-provider-key")
	raw, err := os.ReadFile(filepath.Join(home, "crew-credentials.json"))
	if err != nil || strings.Contains(string(raw), "FAKE-startup-provider-key") {
		t.Fatal("fixture did not make only credential digests")
	}
	if ok, err := identity.Joinable(home); err != nil || !ok {
		t.Fatalf("the real digest writer prevented pairing: %v", err)
	}
}

func TestOpeningPersonalCollectionsPreservesPairingUntilOneIsCreated(t *testing.T) {
	home := t.TempDir()
	vault := knowledge.Open(home)
	if _, err := vault.Status(); err != nil {
		t.Fatal(err)
	}
	if ok, err := identity.Joinable(home); err != nil || !ok {
		t.Fatalf("an empty Personal Library prevented pairing: %v, %v", ok, err)
	}
	if _, err := vault.CreateCollection("My research"); err != nil {
		t.Fatal(err)
	}
	if ok, err := identity.Joinable(home); err != nil || ok {
		t.Fatalf("a saved personal collection must prevent pairing: %v, %v", ok, err)
	}
}

const startupChat = "v3/projects/project/chat/.cell"

func startupFile(t *testing.T, home, name, text string) {
	t.Helper()
	path := filepath.Join(home, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

// firstStart uses the actual database owners and history reader, including the
// worker's empty-chat cursor and waiting job rather than an invented SQLite shape.
func firstStart(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	// This fixture tests joinability, not learning.
	if err := config.WriteMemoryEnabled(home, false); err != nil {
		t.Fatal(err)
	}
	if _, err := identity.EnsureSolo(home); err != nil {
		t.Fatal(err)
	}
	graph, err := store.Open(filepath.Join(home, "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.Close(); err != nil {
		t.Fatal(err)
	}
	autos, err := automation.Open(filepath.Join(home, "v3/automations"))
	if err != nil {
		t.Fatal(err)
	}
	if err := autos.Close(); err != nil {
		t.Fatal(err)
	}
	// The app opens personal Afi's brain at start (57338bbc6d).
	brain, err := afistore.Open(filepath.Join(home, "v3/afibrain"))
	if err != nil {
		t.Fatal(err)
	}
	if err := brain.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app.lock", "teams.json.lock", "v3/automations/clock.lock", "v3/automations/clock.log", "v3/automations/environment.salt", "v3/automations/windows/window", "v3/projects/project/chat/meta.lock", startupChat + "/.furrowpolicy"} {
		startupFile(t, home, name, "")
	}
	startupFile(t, home, "model-catalog-a88839f814a18779.json", "{}")
	startupFile(t, home, "v3/projects/project/chat/meta.json", `{"id":"chat","workspace":"/project"}`)
	startupFile(t, home, startupChat+"/transcript.jsonl", "{\"type\":\"session\",\"id\":\"chat\",\"cwd\":\"/project\"}\n")
	for _, name := range []string{"meta.json", "session.json", "memories.jsonl"} {
		startupFile(t, home, startupChat+"/"+name, "")
	}
	vault := knowledge.Open(home)
	// The ceiling is for building the fixture, not a claim about how fast the
	// worker is: a loaded machine must not turn setup into a failure.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Memory off reads no history until the Memory page asks, so the fixture asks.
	if err := vault.AskDiscovery(); err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	guard.Go("identity/startup-fixture", func() {
		done <- vault.Run(ctx, session.KnowledgeHistory(filepath.Join(home, "v3/projects")), func() string { return "" })
	})
	for {
		snapshot, err := vault.Status()
		if err != nil {
			cancel()
			<-done
			t.Fatal(err)
		}
		// With learning pinned off, the empty inventory stays unbuilt.
		if snapshot.Build.Phase == knowledge.BuildUnbuilt {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("startup knowledge worker did not finish", <-done)
		}
		// A short pause rather than a spin: every status read opens the worker's
		// own database, and spinning on it starves the writer being waited for.
		select {
		case <-ctx.Done():
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	<-done
	return home
}

func startupSQL(t *testing.T, home, path, query string) {
	t.Helper()
	uri := sqliteuri.File(filepath.Join(home, path))
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

// L4-H2, fix round 2: a real first-start shape can join, while every form of
// submitted work, stored knowledge and unknown state retains the refusal.
func TestL4Fix2FirstStartCanJoin(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*testing.T, string)
	}{
		{"only opened", nil},
		{"sent turn", func(t *testing.T, h string) {
			startupFile(t, h, startupChat+"/transcript.jsonl", "{\"type\":\"message\",\"role\":\"user\",\"content\":\"hello\"}\n")
		}},
		{"tracked item", func(t *testing.T, h string) { startupFile(t, h, startupChat+"/state.json", `{"tracked":["result"]}`) }},
		{"chat memory", func(t *testing.T, h string) { startupFile(t, h, startupChat+"/memories.jsonl", `{"text":"remember"}`) }},
		{"automation", func(t *testing.T, h string) {
			autos, err := automation.Open(filepath.Join(h, "v3/automations"))
			if err != nil {
				t.Fatal(err)
			}
			defer autos.Close()
			_, err = autos.Create(automation.Automation{Title: "remind", Schedule: automation.Schedule{At: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}, Action: automation.Action{Say: "hello"}, Workspace: "/project"})
			if err != nil {
				t.Fatal(err)
			}
		}},
		{"knowledge page", func(t *testing.T, h string) {
			startupSQL(t, h, "knowledge/knowledge.sqlite", `INSERT INTO pages VALUES ('page','My note','profile','{}')`)
		}},
		{"titled session", func(t *testing.T, h string) {
			startupSQL(t, h, "graph.db", `INSERT INTO sessions(id,title,created_at,last_active_at) VALUES('sent','My work','now','now')`)
		}},
		{"posted message fingerprint", func(t *testing.T, h string) {
			startupSQL(t, h, "graph.db", `INSERT INTO message_refs(seq,session_id,ref_key) VALUES(1,'sent','fingerprint')`)
		}},
		{"unknown file", func(t *testing.T, h string) { startupFile(t, h, "my-work", "keep") }},
		{"unknown catalog filename", func(t *testing.T, h string) { startupFile(t, h, "model-catalog-my-notes.json", "keep my work") }},
		{"unknown graph table", func(t *testing.T, h string) { startupSQL(t, h, "graph.db", `CREATE TABLE future_work (data TEXT)`) }},
		{"unknown knowledge state", func(t *testing.T, h string) {
			startupSQL(t, h, "knowledge/knowledge.sqlite", `INSERT INTO state VALUES('future-work','{}')`)
		}},
		{"automation run conversation", func(t *testing.T, h string) {
			startupSQL(t, h, "v3/automations/automations.db", `INSERT INTO run_conversations VALUES (1,'order-run-1')`)
		}},
		{"afi commitment", func(t *testing.T, h string) {
			brain, err := afistore.Open(filepath.Join(h, "v3/afibrain"))
			if err != nil {
				t.Fatal(err)
			}
			defer brain.Close()
			if _, err := brain.AddCommitment(context.Background(), afibrain.ScopePersonal, afistore.CommitmentInput{By: "me", To: "team", What: "send the deck"}); err != nil {
				t.Fatal(err)
			}
		}},
		{"unknown afi brain table", func(t *testing.T, h string) {
			startupSQL(t, h, "v3/afibrain/afi-brain.db", `CREATE TABLE future_work (data TEXT)`)
		}},
		{"unknown automation table", func(t *testing.T, h string) {
			startupSQL(t, h, "v3/automations/automations.db", `CREATE TABLE future_work (data TEXT)`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := firstStart(t)
			if ok, err := identity.Joinable(home); err != nil || !ok {
				t.Fatalf("first start cannot join: %v %v", ok, err)
			}
			if tc.change != nil {
				tc.change(t, home)
				if ok, err := identity.Joinable(home); ok {
					t.Fatalf("work was called empty: %v", err)
				}
			}
		})
	}
}

// L4-H2: Narrow startup rows must not block the base memory merge, and an
// unknown graph event must still refuse a move even when its projections are empty.
// Opening the Memory page with nothing else done is still a first start: the ask
// it leaves for the knowledge worker is not the person's work.
func TestL4Fix2AnOpenedMemoryPageCanJoin(t *testing.T) {
	home := firstStart(t)
	startupFile(t, home, "knowledge/.discovery-asked", "")
	joinable, err := identity.Joinable(home)
	if err != nil {
		t.Fatal(err)
	}
	if !joinable {
		t.Fatal("the Memory page's ask for a chat count made this home unable to join")
	}
}

func TestL4Fix2GraphMemoryRemainsJoinable(t *testing.T) {
	home := firstStart(t)
	graph, err := store.Open(filepath.Join(home, "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = graph.AddMemory(store.Memory{Owner: store.OwnerUser, Text: "My hand-edited memory"})
	if err != nil {
		graph.Close()
		t.Fatal(err)
	}
	if err := graph.Close(); err != nil {
		t.Fatal(err)
	}
	if ok, err := identity.Joinable(home); !ok || err != nil {
		t.Fatalf("memory merge refused: %v %v", ok, err)
	}
	startupSQL(t, home, "graph.db", `INSERT INTO events(ts,node_id,kind,payload) VALUES('now','root','unknown_work','{}')`)
	if ok, err := identity.Joinable(home); ok || err != nil {
		t.Fatalf("unknown work event: %v %v", ok, err)
	}
}

// A first start where the person turned memory on is still a first start.
func TestL4Fix2MemoryOnFirstStartCanJoin(t *testing.T) {
	home := t.TempDir()
	if _, err := identity.EnsureSolo(home); err != nil {
		t.Fatal(err)
	}
	if err := config.WriteMemoryEnabled(home, true); err != nil {
		t.Fatal(err)
	}
	vault := knowledge.Open(home)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	done := make(chan error, 1)
	guard.Go("identity/startup-fixture-on", func() {
		done <- vault.Run(ctx, session.KnowledgeHistory(filepath.Join(home, "v3/projects")), func() string { return "" })
	})
	for {
		snapshot, err := vault.Status()
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Build.Phase == knowledge.BuildWaiting {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("memory-on worker did not reach waiting", <-done)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if ok, err := identity.Joinable(home); err != nil || !ok {
		t.Fatalf("a first start with memory on cannot join: %v %v", ok, err)
	}
	if err := vault.Capture(knowledge.Source{ID: "work", Session: "chat", Role: "user", TS: time.Now().UTC().Format(time.RFC3339Nano), Text: "Cedar queues jobs."}); err != nil {
		t.Fatal(err)
	}
	if ok, err := identity.Joinable(home); err != nil || ok {
		t.Fatalf("a home with a real memory source can join: %v %v", ok, err)
	}
}
