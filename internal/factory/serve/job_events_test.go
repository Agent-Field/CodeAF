package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/live"
	"github.com/Agent-Field/codeaf/internal/guard"
)

func jobEventsHandler(t *testing.T, root string) *Handler {
	t.Helper()
	h := New(factory.Seam{}, Config{Root: root, AccessToken: "outcome-test-token", Mode: api.FactorySolo})
	t.Cleanup(h.Close)
	return h
}

func jobEventsRequest(h *Handler, query string) *httptest.ResponseRecorder {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r := httptest.NewRequest(http.MethodGet, "/v1/job-events"+query, nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer outcome-test-token")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func decodeJobEvents(t *testing.T, w *httptest.ResponseRecorder) api.JobEvents {
	t.Helper()
	var got api.JobEvents
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Events == nil {
		t.Fatalf("job events: %d %s", w.Code, w.Body.String())
	}
	return got
}

// E3, E5, E6: the HTTP cursor survives a handler restart; live ticks do not count.
func TestJobEventsReadCursorAndHandlerRestart(t *testing.T) {
	root := t.TempDir()
	h := jobEventsHandler(t, root)
	initial := decodeJobEvents(t, jobEventsRequest(h, ""))
	if !initial.Reset || initial.Cursor != 0 || len(initial.Events) != 0 {
		t.Fatalf("initial: %+v", initial)
	}
	zero := decodeJobEvents(t, jobEventsRequest(h, "?after=0"))
	if zero.Reset || zero.Cursor != 0 {
		t.Fatalf("zero: %+v", zero)
	}
	if err := live.Append(root, live.New(live.OutcomeKind, 1, live.Outcome{Job: 1, Kind: "finished"}), live.New("machine", 0, live.Payload{})); err != nil {
		t.Fatal(err)
	}
	h.Close()
	reopened := jobEventsHandler(t, root)
	got := decodeJobEvents(t, jobEventsRequest(reopened, "?after=0&limit=1"))
	if got.Reset || got.Cursor != 1 || got.More || len(got.Events) != 1 || got.Events[0].Seq != 1 {
		t.Fatalf("reopened: %+v", got)
	}
	got = decodeJobEvents(t, jobEventsRequest(reopened, "?after=1"))
	if got.Reset || got.Cursor != 1 || len(got.Events) != 0 {
		t.Fatalf("caught up: %+v", got)
	}
}

// E5, E14: malformed values are 400; a handler without a root resets with [].
func TestJobEventsQueryValidationAndEmptyRoot(t *testing.T) {
	h := jobEventsHandler(t, "")
	for _, query := range []string{"?after=-1", "?after=x", "?after=", "?after=0&after=1", "?limit=0", "?limit=501", "?limit=x", "?wait=-1", "?wait=16", "?wait=0.5", "?wait="} {
		w := jobEventsRequest(h, query)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"error"`) {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body.String())
		}
	}
	got := decodeJobEvents(t, jobEventsRequest(h, "?after=0&wait=15"))
	if !got.Reset || got.Cursor != 0 || got.More || len(got.Events) != 0 {
		t.Fatalf("empty root: %+v", got)
	}
}

// E7: repository visibility is identical to live events; hidden seqs are consumed.
func TestJobEventsVisibilityMovesPastHiddenJobs(t *testing.T) {
	h, clock, g := visibilityFloor(t, map[string]map[string]bool{"priya": {"acme/api": true}})
	token := signViewer(t, h, g, clock, "priya")
	queueAs(t, h, token, false)
	for _, job := range []int{1, 2, 3} {
		if err := live.Append(h.eventRoot(), live.New(live.OutcomeKind, job, live.Outcome{Job: job, Kind: "finished"})); err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/v1/job-events?after=0&limit=2", nil)
	r.RemoteAddr = "192.0.2.1:9"
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	got := decodeJobEvents(t, w)
	if got.Cursor != 2 || !got.More || len(got.Events) != 1 || got.Events[0].Job != 1 {
		t.Fatalf("visible outcomes: %+v", got)
	}
	r.URL.RawQuery = "after=2"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	got = decodeJobEvents(t, w)
	if got.Cursor != 3 || got.More || len(got.Events) != 1 || got.Events[0].Job != 3 {
		t.Fatalf("continued: %+v", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	r.URL.RawQuery = "after=1&limit=1&wait=15"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	got = decodeJobEvents(t, w)
	if got.Cursor != 3 || got.More || len(got.Events) != 1 || got.Events[0].Job != 3 {
		t.Fatalf("long poll past hidden outcome: %+v", got)
	}
}

func waitForJobEventsJoin(t *testing.T, h *Handler) {
	t.Helper()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	joined := func() bool {
		h.watch.hub.mu.Lock()
		defer h.watch.hub.mu.Unlock()
		return len(h.watch.hub.subs) != 0
	}
	for !joined() {
		select {
		case <-tick.C:
		case <-timer.C:
			t.Fatal("long poll did not join")
		}
	}
}

// E11: an empty read joins first, then returns promptly on the next outcome.
func TestJobEventsLongPollReturnsOnOutcome(t *testing.T) {
	root := t.TempDir()
	h := jobEventsHandler(t, root)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r := httptest.NewRequest(http.MethodGet, "/v1/job-events?after=0&wait=15", nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer outcome-test-token")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	guard.Go("job outcome long poll test", func() {
		defer close(done)
		h.ServeHTTP(w, r)
	})
	waitForJobEventsJoin(t, h)
	if err := live.Append(root, live.New(live.OutcomeKind, 1, live.Outcome{Job: 1, Kind: "finished"})); err != nil {
		t.Fatal(err)
	}
	h.watch.hub.send("1")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("outcome did not release the long poll")
	}
	got := decodeJobEvents(t, w)
	if got.Reset || len(got.Events) != 1 || got.Cursor != 1 {
		t.Fatalf("long poll: %+v", got)
	}
}

// E11: existing events and resets are immediate, idle waits end at their bound.
func TestJobEventsLongPollImmediateAndTimeout(t *testing.T) {
	root := t.TempDir()
	h := jobEventsHandler(t, root)
	if err := live.Append(root, live.New(live.OutcomeKind, 1, live.Outcome{Job: 1, Kind: "finished"})); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"?wait=15", "?after=0&wait=15", "?after=99&wait=15"} {
		start := time.Now()
		got := decodeJobEvents(t, jobEventsRequest(h, query))
		if time.Since(start) > time.Second || (!got.Reset && len(got.Events) != 1) {
			t.Fatalf("immediate %s: %+v", query, got)
		}
	}
	start := time.Now()
	got := decodeJobEvents(t, jobEventsRequest(h, "?after=1&wait=1"))
	if elapsed := time.Since(start); elapsed < 900*time.Millisecond || elapsed > 2*time.Second || got.Reset || got.Cursor != 1 || len(got.Events) != 0 {
		t.Fatalf("idle: %+v after %v", got, elapsed)
	}
	withoutWatch := &Handler{config: Config{Root: root}}
	w := httptest.NewRecorder()
	start = time.Now()
	withoutWatch.jobEvents(w, httptest.NewRequest(http.MethodGet, "/v1/job-events?after=1&wait=15", nil))
	if got := decodeJobEvents(t, w); time.Since(start) > time.Second || got.Cursor != 1 {
		t.Fatalf("no watch: %+v", got)
	}
}

// A GAP AN OLDER WRITER LEFT RESETS A READER ONCE. An older codeaf writes the
// live record without outcomes_through, so the record says outcomes may be
// missing from where it stopped. The Factory used to answer every read with
// reset at once, long poll or not, until its own next write closed the gap;
// on an idle Factory with no runners that never came, and an engine that
// followed it read back to back. The first read that finds the gap now closes
// it, so the reader resets once and then waits for outcomes as usual.
func TestJobEventsGapResetsOnce(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, live.File), []byte(`{"next":3,"events":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	h := jobEventsHandler(t, root)
	resets := 0
	cursor := int64(0)
	for i := range 3 {
		start := time.Now()
		got := decodeJobEvents(t, jobEventsRequest(h, "?after="+strconv.FormatInt(cursor, 10)+"&wait=1"))
		took := time.Since(start)
		if got.Reset {
			resets++
		} else if took < 900*time.Millisecond {
			t.Fatalf("read %d answered at once without an outcome: %+v", i+1, got)
		}
		cursor = got.Cursor
	}
	if resets != 1 {
		t.Fatalf("a gap reset the reader %d times in 3 reads, want 1", resets)
	}
	// The gap is closed in the record itself: a later outcome is read in turn.
	if err := live.Append(root, live.New(live.OutcomeKind, 1, live.Outcome{Job: 1, Kind: "finished"})); err != nil {
		t.Fatal(err)
	}
	got := decodeJobEvents(t, jobEventsRequest(h, "?after="+strconv.FormatInt(cursor, 10)))
	if got.Reset || len(got.Events) != 1 || got.Events[0].Seq != cursor+1 {
		t.Fatalf("after the gap: %+v", got)
	}
}

// OUTCOMES OF A PRIVATE WORKSTREAM'S JOB FOLLOW WORKSTREAM VISIBILITY, whatever
// the repository filter says: another member and the operator do not learn its
// id or title from /v1/job-events, while its owner still reads it.
func TestJobEventsHidePrivateWorkstreamJobs(t *testing.T) {
	o := newWSOrg(t)
	priv := o.create(t, "abir", api.WorkstreamNew{Name: "Secret", Private: true})
	shared := o.create(t, "abir", api.WorkstreamNew{Name: "Shared", Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_platform"}})

	privJob, err := o.st.Create(factory.Item{Title: "Private secret job", Repo: "acme/api", State: factory.StateShipped, PolicyGroup: priv.ID})
	if err != nil {
		t.Fatal(err)
	}
	sharedJob, err := o.st.Create(factory.Item{Title: "Shared job", Repo: "acme/api", State: factory.StateShipped, PolicyGroup: shared.ID})
	if err != nil {
		t.Fatal(err)
	}
	o.do(t, "abir", "PUT", "/v1/workstreams/"+priv.ID+"/jobs/"+strconv.Itoa(privJob.ID), -1, nil, 200, nil)
	o.do(t, "abir", "PUT", "/v1/workstreams/"+shared.ID+"/jobs/"+strconv.Itoa(sharedJob.ID), -1, nil, 200, nil)

	if err := live.Append(
		o.h.eventRoot(),
		live.New(live.OutcomeKind, privJob.ID, live.Outcome{Job: privJob.ID, Kind: "finished", Title: privJob.Title, How: "closed_locally"}),
		live.New(live.OutcomeKind, sharedJob.ID, live.Outcome{Job: sharedJob.ID, Kind: "finished", Title: sharedJob.Title, How: "closed_locally"}),
	); err != nil {
		t.Fatal(err)
	}

	readIDs := func(who string) []int {
		t.Helper()
		var got api.JobEvents
		o.do(t, who, "GET", "/v1/job-events?after=0", -1, nil, 200, &got)
		ids := make([]int, 0, len(got.Events))
		for _, ev := range got.Events {
			ids = append(ids, ev.Job)
		}
		return ids
	}

	if ids := readIDs("abir"); len(ids) != 2 || ids[0] != privJob.ID || ids[1] != sharedJob.ID {
		t.Fatalf("owner of private workstream got %v; want [%d %d]", ids, privJob.ID, sharedJob.ID)
	}
	if ids := readIDs("santosh"); len(ids) != 1 || ids[0] != sharedJob.ID {
		t.Fatalf("another member got %v; want [%d]", ids, sharedJob.ID)
	}
	if ids := readIDs("owner"); len(ids) != 1 || ids[0] != sharedJob.ID {
		t.Fatalf("operator got %v; want [%d]", ids, sharedJob.ID)
	}
}
