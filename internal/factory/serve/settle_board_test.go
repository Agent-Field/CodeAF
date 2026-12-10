package serve

import (
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestUnchangedHeldFloorSkipsSettleAndExpiredHoldSettlesNextRequest(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC).UnixNano())
	now := func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	job, err := st.Create(factory.Item{Kind: factory.KindIssue, Assignee: "sam", State: factory.StateQueued, Stages: []factory.Stage{{Name: "code", Kind: factory.StageChat, On: true}}})
	if err != nil {
		t.Fatal(err)
	}
	h := New(factory.LocalSeam(st, now()), Config{Store: st, Now: now, LeaseOptions: lease.Options{Now: now}})
	t.Cleanup(h.Close)
	held, err := h.workers.desk.Pull(lease.Worker{ID: "worker", Handle: "sam", Machine: "mac"})
	if err != nil {
		t.Fatal(err)
	}
	var lists atomic.Int64
	h.floorList = func(st *store.Store) ([]factory.Item, error) {
		lists.Add(1)
		b, err := st.SharedBoard()
		if err != nil {
			return nil, err
		}
		return b.Items, nil
	}
	request := func() {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/v1/about", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("request: %d %s", w.Code, w.Body)
		}
	}
	for range 3 {
		request()
	}
	before := lists.Load()
	for range 16 {
		request()
	}
	if n := lists.Load() - before; n != 0 {
		t.Fatalf("unchanged held floor settled %d times", n)
	}
	// Pure heartbeat writes must not turn a busy floor into a fresh settle.
	clock.Add(int64(lease.RenewalSettles))
	held, err = h.workers.desk.Heartbeat(job.ID, "worker")
	if err != nil {
		t.Fatal(err)
	}
	request()
	if n := lists.Load() - before; n != 0 {
		t.Fatalf("heartbeat-only rewrite settled the floor %d times", n)
	}

	clock.Store(held.ExpiresAt.Add(time.Nanosecond).UnixNano())
	request()
	if lists.Load() == before {
		t.Fatal("expired hold did not invalidate the idle settle")
	}
	live, err := h.workers.desk.Live()
	if err != nil || len(live) != 0 {
		t.Fatalf("expired hold remained live: %v, %v", live, err)
	}
	cur, err := st.Get(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.State == factory.StateRunning {
		t.Fatal("expired worker execution stayed running")
	}
}
