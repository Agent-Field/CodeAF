package serve

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestHotBoardReadsReuseOneVersionAndSeeOneEdit(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for range 40 {
		if _, err := st.Create(factory.Item{Kind: factory.KindIssue, Title: "before", State: factory.StateShipped}); err != nil {
			t.Fatal(err)
		}
	}
	h := New(factory.LocalSeam(st, now), Config{Store: st, Mode: api.FactorySolo, Now: func() time.Time { return now }})
	t.Cleanup(h.Close)
	request := func(path string) {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	for _, p := range []string{"/v1/queue", "/v1/jobs/1", "/v1/workstreams"} {
		request(p)
	}
	board, err := st.SharedBoard()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(board.Items)
	builds, reads, views := st.BoardBuilds(), st.JobFileReads(), h.queueViews.builds.Load()
	listings := st.FullListings()
	for range 8 {
		for _, p := range []string{"/v1/queue", "/v1/jobs/1", "/v1/workstreams"} {
			request(p)
		}
	}
	if st.FullListings() != listings {
		t.Fatalf("hot reads made %d full listings", st.FullListings()-listings)
	}
	if st.BoardBuilds() != builds || st.JobFileReads() != reads || h.queueViews.builds.Load() != views {
		t.Fatalf("unchanged requests: board builds +%d, reads +%d, queue views +%d", st.BoardBuilds()-builds, st.JobFileReads()-reads, h.queueViews.builds.Load()-views)
	}
	after, _ := json.Marshal(board.Items)
	if string(before) != string(after) {
		t.Fatal("rendering mutated shared jobs")
	}
	if err := st.Update(1, func(it *factory.Item) error { it.Title = "after"; return nil }); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		request("/v1/queue")
		request("/v1/jobs/1")
	}
	if st.BoardBuilds() != builds+1 || h.queueViews.builds.Load() != views+1 {
		t.Fatalf("one edit: board builds +%d, queue views +%d", st.BoardBuilds()-builds, h.queueViews.builds.Load()-views)
	}
}

func TestWorkstreamBoardIndexRefreshesMembershipAndAccess(t *testing.T) {
	o := jobOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Indexed"})
	job := o.santoshJob(t, ws.ID)
	o.h.seam.Load = factory.LocalSeam(o.st, o.now).ReadOnlyLoad
	sharePath := "/v1/workstreams/" + ws.ID + "/shares"
	shares := []api.Share{{Kind: "person", ID: "abir", Role: "view"}}
	o.do(t, "santosh", "PUT", sharePath, -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	paths := []string{"/v1/workstreams", "/v1/workstreams/" + ws.ID, "/v1/workstreams/" + ws.ID + "/tasks", "/v1/jobs/" + strconv.Itoa(job.ID), "/v1/queue"}
	for _, path := range paths {
		o.do(t, "abir", "GET", path, -1, nil, 200, nil)
	}
	builds, reads, indexes := o.st.BoardBuilds(), o.st.JobFileReads(), o.h.workstreamBoard.builds.Load()
	for range 5 {
		for _, path := range paths {
			o.do(t, "abir", "GET", path, -1, nil, 200, nil)
		}
	}
	if o.st.BoardBuilds() != builds || o.st.JobFileReads() != reads || o.h.workstreamBoard.builds.Load() != indexes {
		t.Fatalf("unchanged workstream reads rebuilt board/index or read jobs: +%d/+%d/+%d", o.st.BoardBuilds()-builds, o.h.workstreamBoard.builds.Load()-indexes, o.st.JobFileReads()-reads)
	}
	shares = []api.Share{}
	o.do(t, "santosh", "PUT", sharePath, -1, api.WorkstreamSharesPut{Shares: &shares}, 200, nil)
	o.do(t, "abir", "GET", "/v1/jobs/"+strconv.Itoa(job.ID), -1, nil, 404, nil)
	// Membership alone is independent of job versions.
	member, err := o.st.JobWorkstreams()
	if err != nil {
		t.Fatal(err)
	}
	groups, _, err := o.h.indexedWorkstreams(member)
	if err != nil || len(groups[ws.ID]) != 1 {
		t.Fatalf("initial index: %v, %v", groups, err)
	}
	member[job.ID] = "ws_elsewhere"
	moved, _, err := o.h.indexedWorkstreams(member)
	if err != nil || len(moved["ws_elsewhere"]) != 1 || len(groups[ws.ID]) != 1 {
		t.Fatal("membership-only edit failed or changed old index")
	}
}

func TestQueueViewsRefreshSelectionDayAndDoNotCacheAuthorization(t *testing.T) {
	h := &Handler{}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	items := []factory.Item{{ID: 1, Kind: factory.KindIssue, State: factory.StateQueued}, {ID: 2, Kind: factory.KindIssue, State: factory.StateQueued}}
	b := &factory.Board{Items: items}
	full := factory.Snapshot{Items: items, Board: b}
	first := h.queueView(full, now)
	for range 10 {
		if h.queueView(full, now) != first {
			t.Fatal("unchanged derived view rebuilt")
		}
	}
	narrow := full
	narrow.Items = items[:1]
	if view := h.queueView(narrow, now); len(view.positions) != 1 || view == first {
		t.Fatal("selection leaked hidden positions")
	}
	next := h.queueView(full, now.Add(24*time.Hour))
	if next == first || next.week.To == first.week.To {
		t.Fatal("calendar rollover retained week spend")
	}
	if len(h.queueViews.views) > queueViewMost {
		t.Fatal("unbounded derived views")
	}
	if !reflect.DeepEqual(first.positions, lease.QueuePositions(items)) {
		t.Fatal("queue order changed")
	}
}

func TestIdlePullTakesNoExclusiveStoreLocks(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Create(factory.Item{State: factory.StateShipped, Stream: &factory.Stream{}}); err != nil {
		t.Fatal(err)
	}
	h := New(factory.Seam{}, Config{Store: st, PullWait: time.Hour})
	t.Cleanup(h.Close)
	worker := attachIdleWorker(t, h)
	before := st.ExclusiveLocks()
	looks := pullLooks.Load()
	for range 8 {
		h.workers.idleMu.Lock()
		h.workers.idle = nil
		h.workers.idleMu.Unlock()
		ctx, cancel := context.WithCancel(context.Background())
		st.SetOutputPolicy(func() (int, int) { cancel(); return 0, 0 })
		r := httptest.NewRequest("GET", "/v1/workers/pull", nil)
		r.Header.Set("Authorization", "Bearer "+worker.Credential)
		r = r.WithContext(context.WithValue(ctx, workerKey{}, lease.Worker{ID: worker.WorkerID, Machine: worker.RunnerID, Handle: "sam"}))
		h.pullWorker(httptest.NewRecorder(), r)
		cancel()
		if n := st.ExclusiveLocks() - before; n != 0 {
			t.Fatalf("idle pull took %d exclusive store locks", n)
		}
	}
	if n := pullLooks.Load() - looks; n != 8 {
		t.Fatalf("tested %d pull iterations, want 8", n)
	}
	if n := st.ExclusiveLocks() - before; n != 0 {
		t.Fatalf("idle pulls took %d exclusive store locks", n)
	}
}

func TestConcurrentQueueRequestsRespectBoardAdmission(t *testing.T) {
	started, proceed := make(chan struct{}, 8), make(chan struct{})
	seam := factory.Seam{Load: func() (factory.Snapshot, error) { started <- struct{}{}; <-proceed; return factory.Snapshot{}, nil }}
	h := New(factory.Seam{}, Config{Mode: api.FactorySolo})
	h.seam = seam
	t.Cleanup(h.Close)
	h.boardAdmission.limit = 2
	queued := make(chan struct{}, 8)
	h.boardAdmission.onQueue = func() { queued <- struct{}{} }
	var wg sync.WaitGroup
	request := func() {
		defer wg.Done()
		r := httptest.NewRequest("GET", "/v1/queue", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	for range 2 {
		wg.Add(1)
		go request()
		<-started
	}
	for range 6 {
		wg.Add(1)
		go request()
		select {
		case <-queued:
		case <-started:
			t.Fatal("heavy request exceeded the admission limit")
		}
	}
	select {
	case <-started:
		t.Fatal("third heavy request exceeded limit")
	default:
	}
	close(proceed)
	wg.Wait()
	if h.boardAdmission.active != 0 {
		t.Fatal("request admission leaked")
	}
	// Canceled requests leave without taking a slot.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.boardAdmission.enter(ctx); err == nil {
		t.Fatal("canceled request admitted")
	}
}

func TestConcurrentSharedQueueReadersKeepBoardImmutable(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for range 12 {
		if _, err := st.Create(factory.Item{Kind: factory.KindIssue, State: factory.StateShipped, Title: "done", Tier: factory.TierOwner, Stream: &factory.Stream{Log: []factory.LogLine{{Text: "kept"}}, Phases: []factory.Phase{{Name: "proof", State: factory.PhaseDone}}}, AgentFieldSteps: map[string]*factory.AgentFieldRun{"build": {Status: "succeeded"}}, PullRequest: &factory.PullRequest{Number: 1, State: factory.PRMerged}}); err != nil {
			t.Fatal(err)
		}
	}
	h := New(factory.LocalSeam(st, now), Config{Store: st, Mode: api.FactorySolo, Now: func() time.Time { return now }})
	t.Cleanup(h.Close)
	b, err := st.SharedBoard()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(b.Items)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for _, path := range []string{"/v1/queue", "/v1/jobs/1"} {
				r := httptest.NewRequest("GET", path, nil)
				r.RemoteAddr = "127.0.0.1:1234"
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != 200 {
					t.Errorf("%s: %d %s", path, w.Code, w.Body)
				}
			}
		})
	}
	wg.Wait()
	after, _ := json.Marshal(b.Items)
	if string(before) != string(after) {
		t.Fatal("concurrent rendering changed immutable board")
	}
}
