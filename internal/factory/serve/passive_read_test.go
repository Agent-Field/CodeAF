package serve

import (
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

func TestPassiveProjectionUsesOneRevalidatedCaller(t *testing.T) {
	h, token := repoIssuesFloor(t)
	const path = "/v1/test-passive-caller"
	h.markPassiveRead(http.MethodGet, path)
	h.read(path, func(w http.ResponseWriter, r *http.Request) {
		first, ok := h.credential(r)
		if !ok || first.profile == nil {
			t.Fatal("missing request caller")
		}
		h.sessions.mu.Lock()
		delete(h.sessions.ids, sessionHash(token))
		h.sessions.mu.Unlock()
		second, ok := h.credential(r)
		if !ok || second.id != first.id || second.profile.Handle != first.profile.Handle {
			t.Fatal("the same read resolved a different caller")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if w := identityRequest(h, http.MethodGet, path, "", token, nil); w.Code != http.StatusNoContent {
		t.Fatalf("first read: %d %s", w.Code, w.Body)
	}
	if w := identityRequest(h, http.MethodGet, path, "", token, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("next read accepted revoked caller: %d %s", w.Code, w.Body)
	}
}

func TestPassiveProjectionDoesNotReapExpiredRunner(t *testing.T) {
	f := peopleV2Setup(t, "solo")
	job := f.add(t, "owner")
	desk := f.h.workers.desk
	held, err := desk.Pull(lease.Worker{ID: "test-worker", Handle: "owner", Solo: true})
	if err != nil || held.Job != job.ID {
		t.Fatalf("hold: %+v, %v", held, err)
	}
	leaseFile, err := os.ReadFile(desk.Path())
	if err != nil {
		t.Fatal(err)
	}
	f.now = held.ExpiresAt.Add(time.Second)
	const path = "/v1/test-passive-leases"
	f.h.markPassiveRead(http.MethodGet, path)
	f.h.read(path, func(w http.ResponseWriter, r *http.Request) {
		projection := passiveReadOf(r)
		active, err := projection.leases()
		if err != nil || len(active) != 0 {
			t.Fatalf("active leases: %+v, %v", active, err)
		}
		got, _, err := projection.job(job.ID)
		if err != nil || got.State != factory.StateRunning {
			t.Fatalf("saved job: %s, %v", got.State, err)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	f.request(t, http.MethodGet, path, "operator-secret", nil, http.StatusNoContent, nil)
	if after, err := os.ReadFile(desk.Path()); err != nil || string(after) != string(leaseFile) {
		t.Fatalf("passive read changed the claims file: %v", err)
	}
}
