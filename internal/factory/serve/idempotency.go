package serve

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/filelock"
)

type replay struct {
	At     time.Time
	Status int
	Header http.Header
	Body   []byte
}

// replayCache is the fallback for hosts without a store. Store-backed hosts
// lock and persist each key so concurrent servers and restarts share responses.
type replayCache struct {
	mu   sync.Mutex
	rows map[string]replay
}

func (h *Handler) idempotent(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	// Access links establish a caller cookie; replaying a pre-sign-in response could give another opener that cookie.
	// A password door's answer carries a session credential and must never be
	// written to a replay row, on disk or in memory.
	// A preview reads the current audience on every request.
	grantPreview := strings.HasPrefix(r.URL.Path, "/v1/resources/") && strings.HasSuffix(r.URL.Path, "/grants/preview")
	// Bot minting returns a secret once, so it cannot use the reply cache.
	botMint := r.URL.Path == botsPath || strings.HasPrefix(r.URL.Path, botsPath+"/")
	// Add-on sign-in codes are single-use secrets and must never be cached or replayed.
	addonRoute := strings.HasPrefix(r.URL.Path, "/v1/addons/")
	// A bot must reach the item evaluator again even after it has made the same request.
	// Team membership and its allowlist can change while the credential
	// remains valid. The collection handler replays inside those checks.
	teamCollection := strings.HasPrefix(r.URL.Path, "/v1/teams/") && strings.HasSuffix(r.URL.Path, "/collections")
	if r.Method != http.MethodPost || key == "" || teamCollection || grantPreview || botMint || addonRoute || isBotCall(r) || r.URL.Path == "/v1/factory-access" || r.URL.Path == "/v1/auth/password" || r.URL.Path == "/v1/me/password" {
		h.mux.ServeHTTP(w, r)
		return
	}
	// A response belongs to one credential and route, never another person's
	// bearer, browser cookie or worker key. Raw credentials never reach disk.
	sum := sha256.Sum256([]byte(r.Header.Get("Authorization") + "\x00" + r.Header.Get("Cookie") + "\x00" + r.URL.RequestURI() + "\x00" + key))
	id := hex.EncodeToString(sum[:])
	if h.config.Store == nil {
		h.replays.mu.Lock()
		defer h.replays.mu.Unlock()
		if h.replays.rows == nil {
			h.replays.rows = map[string]replay{}
		}
		for k, row := range h.replays.rows {
			if h.clock().Sub(row.At) >= 24*time.Hour {
				delete(h.replays.rows, k)
			}
		}
		row, ok := h.replays.rows[id]
		if !ok || !keepReplay(r, row) {
			row = h.capture(w, r)
			if keepReplay(r, row) {
				h.replays.rows[id] = row
			}
		}
		sendReplay(w, row)
		return
	}
	dir := filepath.Join(h.config.Store.Root(), "idempotency")
	if h.failed(w, os.MkdirAll(dir, 0o700)) {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, id+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if h.failed(w, err) {
		return
	}
	defer f.Close()
	if h.failed(w, filelock.Lock(f, true, false)) {
		return
	}
	defer func() { _ = filelock.Unlock(f) }()
	path := filepath.Join(dir, id+".json")
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		h.failed(w, err)
		return
	}
	var row replay
	if err == nil && h.failed(w, json.Unmarshal(raw, &row)) {
		return
	}
	if row.At.IsZero() || h.clock().Sub(row.At) >= 24*time.Hour || !keepReplay(r, row) {
		row = h.capture(w, r)
		if !keepReplay(r, row) {
			sendReplay(w, row)
			return
		}
		raw, err = json.Marshal(row)
		if h.failed(w, err) {
			return
		}
		if h.failed(w, saveReplay(path+".tmp", raw)) {
			return
		}
		if h.failed(w, os.Rename(path+".tmp", path)) {
			return
		}
	}
	sendReplay(w, row)
}

// keepReplay is whether a keyed answer is kept and replayed for 24 hours. A
// KEYED ANSWER IS REPLAYED UNLESS ITS HANDLER SAID IT COMMITTED NOTHING, so a
// resend can never make a change twice, whatever the first answer's status.
//
// A handler says so with the phase marker (api.PhaseHeader, phase.go): its
// route starts marked and the handler clears the marker immediately before its
// first write. An answer still marked wrote nothing, a refusal or a 5xx alike,
// so it is not kept and the same key runs again once the cause has passed or
// been fixed. An answer given after the first write, including a 5xx, a 408 or
// a lost GitHub answer, is kept. A row an older build kept never carries the
// marker, so it is replayed too.
//
// Worker and runner routes keep their own rule. A retryable worker refusal
// must not become a cached day-long outage. A report refused by validation has
// not committed its results: after a server repair it must be validated again,
// including when an older server cached its 422. Other verbs retain their
// original response and successful reports stay deduplicated. This bridge
// still has a handler-commit/response-cache crash gap; only an acknowledgment
// committed with the job itself can close it.
func keepReplay(r *http.Request, row replay) bool {
	if row.Header.Get(api.PhaseHeader) == api.PhasePreMutation {
		return false
	}
	if api.ReportCommittedNothing(row.Status) &&
		(strings.HasPrefix(r.URL.Path, "/v1/workers/leases/") || strings.HasPrefix(r.URL.Path, "/v1/runners/leases/")) &&
		strings.HasSuffix(r.URL.Path, "/report") {
		return false
	}
	return !workerPath(r.URL.Path) || !api.WorkerResendable(row.Status)
}

// capture runs the handler into a buffer. The phase marker ServeHTTP put on
// the real writer goes into the buffer, where the handler's clearPhase reaches
// it, so the captured row says whether the handler wrote anything.
func (h *Handler) capture(real http.ResponseWriter, r *http.Request) replay {
	w := &replayWriter{header: make(http.Header)}
	if phase := real.Header().Get(api.PhaseHeader); phase != "" {
		w.header.Set(api.PhaseHeader, phase)
	}
	h.mux.ServeHTTP(w, r)
	return replay{At: h.clock(), Status: w.status(), Header: w.Header().Clone(), Body: w.body.Bytes()}
}

// sendReplay answers with row alone: the marker ServeHTTP put on the real
// writer is the row's to carry, and a kept row never carries it.
func sendReplay(w http.ResponseWriter, row replay) {
	w.Header().Del(api.PhaseHeader)
	for k, vals := range row.Header {
		w.Header()[k] = append([]string(nil), vals...)
	}
	w.WriteHeader(row.Status)
	_, _ = w.Write(row.Body)
}

// replayWriter buffers only keyed POST responses; SSE remains on the real writer.
type replayWriter struct {
	header http.Header
	body   bytes.Buffer
	code   int
}

func (w *replayWriter) Header() http.Header { return w.header }
func (w *replayWriter) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
}
func (w *replayWriter) Write(data []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(data)
}
func (w *replayWriter) status() int {
	if w.code == 0 {
		return http.StatusOK
	}
	return w.code
}

// Sync the first response before returning it, just as approval receipts sync
// before publishing. Rename then replaces an expired response atomically.
func saveReplay(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return f.Close()
}
