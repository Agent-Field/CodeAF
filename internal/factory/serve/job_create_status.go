package serve

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/filelock"
	"github.com/Agent-Field/codeaf/internal/fsreplace"
)

type jobCreateMarkerKey struct{}

func jobCreateMarker(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".json")
}

type jobCreateAttempt struct {
	Digest        string    `json:"digest"`
	At            time.Time `json:"at"`
	State         string    `json:"state"`
	Job           int       `json:"job,omitempty"`
	Tracked       bool      `json:"tracked,omitempty"`
	AtomicHandoff bool      `json:"atomic_handoff,omitempty"`
}

func (h *Handler) jobCreateAttemptPath(w http.ResponseWriter, r *http.Request, clientID string) (string, bool) {
	if !api.ValidJobCreateClientID(clientID) {
		h.fail(w, http.StatusUnprocessableEntity, "client_id must be a UUID")
		return "", false
	}
	if !h.requireVerb(w, h.config.Store != nil) {
		return "", false
	}
	handle, err := h.callerHandle(r)
	if h.failed(w, err) {
		return "", false
	}
	handle = factory.NormalizeHandle(handle)
	if handle == "" {
		h.fail(w, http.StatusForbidden, "a signed-in factory caller is required")
		return "", false
	}
	if isBotCall(r) {
		h.fail(w, http.StatusForbidden, "a person must request job create recovery")
		return "", false
	}
	key := sha256.Sum256([]byte(handle + "\x00" + clientID))
	return filepath.Join(h.config.Store.Root(), "job-create-attempts", fmt.Sprintf("%x.json", key)), true
}

func (h *Handler) readJobCreateAttempt(path string) (jobCreateAttempt, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return jobCreateAttempt{State: "absent"}, nil
	}
	if err != nil {
		return jobCreateAttempt{}, err
	}
	var attempt jobCreateAttempt
	if err := json.Unmarshal(data, &attempt); err != nil {
		return jobCreateAttempt{}, err
	}
	// The marker survives a crash before the handler finished or replied.
	// Inspect it only after the status reader or retry has taken the lock.
	if attempt.State == "pending" && attempt.AtomicHandoff {
		job, err := h.config.Store.QueuedWorkstreamJobReceipt(jobCreateMarker(path))
		if err != nil {
			if job > 0 {
				return attempt, nil
			}
			return jobCreateAttempt{}, err
		}
		if job > 0 {
			attempt.State, attempt.Job = "created", job
		} else {
			attempt.State = "absent"
		}
	} else if attempt.State == "pending" && attempt.Tracked {
		items, err := h.config.Store.List()
		if err != nil {
			return jobCreateAttempt{}, err
		}
		for _, item := range items {
			if item.CreateMarker == jobCreateMarker(path) {
				attempt.State, attempt.Job = "created", item.ID
				break
			}
		}
	}
	return attempt, nil
}

func saveJobCreateAttempt(path string, attempt jobCreateAttempt) error {
	raw, err := json.Marshal(attempt)
	if err != nil {
		return err
	}
	if err := saveReplay(path+".new", raw); err != nil {
		return err
	}
	if err := fsreplace.Rename(path+".new", path); err != nil {
		return err
	}
	return fsreplace.SyncDir(filepath.Dir(path))
}

func (h *Handler) visibleCreateReceipt(w http.ResponseWriter, r *http.Request, job int) bool {
	item, err := h.config.Store.Get(job)
	if err != nil || !h.repoVisible(r, itemRepo(item)) || !h.jobVisible(r, item) {
		if !h.authFailed(w, r) {
			h.fail(w, http.StatusNotFound, "job not found")
		}
		return false
	}
	return !h.authFailed(w, r)
}

// statusOfJobCreate checks the lock as well as the durable attempt. A
// writer can hold the lock before it has saved its first pending record.
func (h *Handler) statusOfJobCreate(path string) (jobCreateAttempt, error) {
	lock, err := os.Open(path + ".lock")
	if errors.Is(err, os.ErrNotExist) {
		return h.readJobCreateAttempt(path)
	}
	if err != nil {
		return jobCreateAttempt{}, err
	}
	defer lock.Close()
	if err := filelock.Lock(lock, false, true); err != nil {
		if filelock.IsBusy(err) {
			return jobCreateAttempt{State: "pending"}, nil
		}
		return jobCreateAttempt{}, err
	}
	defer func() { _ = filelock.Unlock(lock) }()
	return h.readJobCreateAttempt(path)
}

func (h *Handler) jobCreateStatus(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	path, ok := h.jobCreateAttemptPath(w, r, clientID)
	if !ok {
		return
	}
	attempt, err := h.statusOfJobCreate(path)
	if h.failed(w, err) {
		return
	}
	if attempt.State == "created" {
		if !h.visibleCreateReceipt(w, r, attempt.Job) {
			return
		}
		if attempt.AtomicHandoff {
			h.finishQueuedWorkstreamHandoff(r.Context(), attempt.Job)
		}
	}
	h.write(w, http.StatusOK, struct {
		Factory api.Factory `json:"factory"`
		api.JobCreateStatus
	}{h.factory, api.JobCreateStatus{State: attempt.State, Job: attempt.Job, ClientID: clientID}})
}

// createJobWithClientID reserves the caller's request before dispatching to the
// usual create handler. Status reads the reservation without waiting for the
// write lock. A request proven to have made no change can run again.
func (h *Handler) createJobWithClientID(w http.ResponseWriter, r *http.Request, clientID string) {
	path, ok := h.jobCreateAttemptPath(w, r, clientID)
	if !ok {
		return
	}
	if r.Header.Get("Idempotency-Key") != "" {
		h.fail(w, http.StatusUnprocessableEntity, "client_id and Idempotency-Key cannot be combined")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		h.fail(w, http.StatusUnprocessableEntity, "job create body could not be read")
		return
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(append([]byte(r.URL.Path+"\x00"), body...)))

	if h.failed(w, os.MkdirAll(filepath.Dir(path), 0o700)) {
		return
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if h.failed(w, err) {
		return
	}
	defer lock.Close()
	if h.failed(w, filelock.Lock(lock, true, false)) {
		return
	}
	defer func() { _ = filelock.Unlock(lock) }()
	attempt, err := h.readJobCreateAttempt(path)
	if h.failed(w, err) {
		return
	}
	if attempt.Digest != "" && attempt.Digest != digest {
		words := "this client_id already names a different job create"
		if attempt.AtomicHandoff && attempt.State == "absent" {
			words = freshWorkstreamHandoffQuote
		}
		h.fail(w, http.StatusConflict, words)
		return
	}
	switch attempt.State {
	case "created":
		if h.visibleCreateReceipt(w, r, attempt.Job) {
			if attempt.AtomicHandoff {
				h.finishQueuedWorkstreamHandoff(r.Context(), attempt.Job)
			}
			h.write(w, http.StatusCreated, api.JobCreated{Factory: h.factory, ID: attempt.Job, ClientID: clientID})
		}
		return
	case "pending":
		h.fail(w, http.StatusConflict, "this job create is still pending")
		return
	}

	var handoff api.NewJob
	atomicHandoff := r.URL.Path == "/v1/jobs" && json.Unmarshal(body, &handoff) == nil &&
		handoff.Source == "hand-off" && handoff.Start == "now" && !handoff.Autostart &&
		strings.TrimSpace(handoff.Workstream) != "" && handoff.HandoffQuote != ""
	attempt = jobCreateAttempt{
		Digest: digest, At: h.clock(), State: "pending", Tracked: h.seam.NewJobTracked != nil || h.seam.NewJobQueued != nil,
		AtomicHandoff: atomicHandoff,
	}
	if h.failed(w, saveJobCreateAttempt(path, attempt)) {
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if attempt.Tracked {
		r = r.WithContext(context.WithValue(r.Context(), jobCreateMarkerKey{}, jobCreateMarker(path)))
	}
	reply := h.capture(w, r)
	switch reply.Status {
	case http.StatusCreated:
		var created api.JobCreated
		if json.Unmarshal(reply.Body, &created) == nil && created.ID > 0 {
			attempt.State, attempt.Job, attempt.At = "created", created.ID, h.clock()
			if h.failed(w, saveJobCreateAttempt(path, attempt)) {
				return
			}
			created.ClientID = clientID
			w.Header().Del(api.PhaseHeader)
			h.write(w, http.StatusCreated, created)
			return
		}
	default:
		if reply.Header.Get(api.PhaseHeader) == api.PhasePreMutation {
			attempt.State = "absent"
			if h.failed(w, saveJobCreateAttempt(path, attempt)) {
				return
			}
		}
	}

	for key, words := range reply.Header {
		w.Header()[key] = words
	}
	w.WriteHeader(reply.Status)
	_, _ = w.Write(reply.Body)
}
