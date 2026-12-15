package serve

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

func TestTokenReadsFollowFileReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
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
	h := &Handler{config: Config{TokensPath: path}}
	save("first")
	if _, ok := h.identifyToken("first"); !ok {
		t.Fatal("first token refused")
	}
	save("other")
	if _, ok := h.identifyToken("first"); ok {
		t.Fatal("old token accepted after same-size, same-time replacement")
	}
	if _, ok := h.identifyToken("other"); !ok {
		t.Fatal("replacement refused")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Replace(data, []byte("other"), []byte("third"), 1), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.identifyToken("other"); ok {
		t.Fatal("old token accepted after an in-place edit with restored mtime")
	}
	if _, ok := h.identifyToken("third"); !ok {
		t.Fatal("in-place edit ignored")
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.identifyToken("third"); ok {
		t.Fatal("broken file kept previous access")
	}
	save("first")
	if _, ok := h.identifyToken("first"); !ok {
		t.Fatal("repaired file ignored")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.identifyToken("first"); ok {
		t.Fatal("missing file kept previous access")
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
