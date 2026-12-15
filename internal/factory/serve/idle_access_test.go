package serve

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

func TestTokenReadsFollowFileReplacement(t *testing.T) {
	for _, kind := range []string{"rewrite", "rename", "permission", "malformed", "missing"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tokens.json")
			h := &Handler{config: Config{TokensPath: path, AccessToken: "host"}}
			at := time.Unix(100, 0)
			save := func(secret string) {
				t.Helper()
				if err := tokens.Save(path, []tokens.Token{{ID: "link", Token: secret}}); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, at, at); err != nil {
					t.Fatal(err)
				}
			}
			save("first")
			if _, ok := h.identifyToken("first"); !ok {
				t.Fatal("first token refused")
			}
			switch kind {
			case "rewrite":
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, bytes.Replace(data, []byte("first"), []byte("other"), 1), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, at, at); err != nil {
					t.Fatal(err)
				}
			case "rename":
				save("other")
			case "permission":
				if err := os.Chmod(path, 0200); err != nil {
					t.Fatal(err)
				}
				if _, err := os.ReadFile(path); err == nil {
					t.Skip("this user can still read a write-only file")
				} else if !errors.Is(err, os.ErrPermission) {
					t.Fatal(err)
				}
			case "malformed":
				if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			if _, ok := h.identifyToken("first"); ok {
				t.Fatal("old token still accepted")
			}
			if _, ok := h.identifyToken("host"); !ok {
				t.Fatal("file change denied the host token")
			}
			if kind != "rewrite" && kind != "rename" {
				save("other")
			}
			if _, ok := h.identifyToken("other"); !ok {
				t.Fatal("replacement refused")
			}
		})
	}
}

// A read racing a rename may see either complete document. Once the rename
// finishes, no earlier read may cause the next lookup to reuse the old rows.
func TestTokenReadsDuringReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	h := &Handler{config: Config{TokensPath: path}}
	save := func(id string) {
		t.Helper()
		if err := tokens.Save(path, []tokens.Token{{ID: id, Token: id}}); err != nil {
			t.Fatal(err)
		}
	}
	save("0")
	for i := 1; i <= 10; i++ {
		next := strconv.Itoa(i)
		read := make(chan []tokens.Token, 1)
		go func() { read <- h.tokenRows() }()
		save(next)
		rows := <-read
		if len(rows) != 1 || rows[0].ID != rows[0].Token || (rows[0].ID != next && rows[0].ID != strconv.Itoa(i-1)) {
			t.Fatal("read did not return a complete version")
		}
		if id, ok := h.identifyToken(next); !ok || id != next {
			t.Fatal("new token refused after concurrent replacement")
		}
	}
}

func TestTokenRowsAreIndependent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	h := &Handler{config: Config{TokensPath: path}}
	want := []tokens.Token{{
		ID: "link", Token: "first",
		Profile: &tokens.Profile{Handle: "sam", Scopes: []string{"read"}},
		Joiners: []tokens.Joiner{{Profile: tokens.Profile{Handle: "pat", Scopes: []string{"read"}}}},
		Invite:  &tokens.Invite{Workstreams: []string{"one"}},
	}}
	if err := tokens.Save(path, want); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		rows := h.tokenRows()
		if !reflect.DeepEqual(rows, want) {
			t.Fatal("an earlier reader changed the saved rows")
		}
		rows[0].Token = "edited"
		rows[0].Profile.Handle = "edited"
		rows[0].Profile.Scopes[0] = "edited"
		rows[0].Joiners[0].Profile.Handle = "edited"
		rows[0].Joiners[0].Profile.Scopes[0] = "edited"
		rows[0].Invite.Name = "edited"
		rows[0].Invite.Workstreams[0] = "edited"
	}
}

func TestUnchangedTokenExpires(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	now := time.Unix(100, 0)
	h := &Handler{config: Config{TokensPath: path}, sessions: &accessSessions{now: func() time.Time { return now }}}
	if err := tokens.Save(path, []tokens.Token{{ID: "link", Token: "first", Expires: now.Add(time.Second)}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.identifyToken("first"); !ok {
		t.Fatal("live token refused")
	}
	now = now.Add(time.Second)
	if got := h.classifyToken("first").reason; got != factory.LinkExpired {
		t.Fatalf("at expiry got %q, want expired", got)
	}
}

// Exercise the handler with a fixed clock so the benchmark measures a quiet
// heartbeat between durable renewals, including authorization and presence.
func BenchmarkIdleRunnerHeartbeat(b *testing.B) {
	st, err := store.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	path := filepath.Join(b.TempDir(), "tokens.json")
	var rows []tokens.Token
	for i := range 12 {
		id := strconv.Itoa(i)
		rows = append(rows, tokens.Token{ID: id, Token: "fixture-" + id})
	}
	if err := tokens.Save(path, rows); err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	trust := true
	h := New(factory.Seam{}, Config{LoopbackTrust: &trust, Store: st, TokensPath: path, LeaseOptions: lease.Options{Now: func() time.Time { return now }}})
	b.Cleanup(h.Close)
	worker := attachIdleWorker(b, h)
	if _, err := st.Create(factory.Item{Title: "busy", State: factory.StateQueued, Assignee: "sam"}); err != nil {
		b.Fatal(err)
	}
	held, err := h.workers.desk.Pull(lease.Worker{ID: worker.WorkerID, Handle: "sam"})
	if err != nil {
		b.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/workers/leases/"+held.ID+"/heartbeat", nil)
	req.Header.Set("Authorization", "Bearer "+worker.Credential)
	b.ReportAllocs()
	for b.Loop() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("heartbeat: %d %s", w.Code, w.Body.String())
		}
	}
}
