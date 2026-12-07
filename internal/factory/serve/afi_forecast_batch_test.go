package serve

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// Keep the per-item reads as an oracle for the wire reply and its cost.
func (h *Handler) fillRunsPerTask(ws string, all []factory.WorkstreamTask) {
	for i := range all {
		t := &all[i]
		t.Run, t.Queue = nil, nil
		if t.State != factory.TaskRunning || t.DoneBy.Kind != factory.TaskByAfi {
			continue
		}
		run := &factory.TaskRunNow{Live: h.taskTurnRunning(ws, t.ID)}
		d := &h.agentDesk
		d.mu.Lock()
		place := d.placeLocked(taskRunKey{ws, t.ID})
		watch := d.watch[taskRunKey{ws, t.ID}]
		d.mu.Unlock()
		if watch != nil {
			run.Now, run.Steps, run.USD = watch.facts()
			run.USD = math.Round(run.USD*10000) / 10000
		}
		if place > 0 {
			t.Queue = &factory.TaskQueue{Place: place}
		}
		if h.config.Store != nil {
			if l, ok, err := h.config.Store.TaskRunOf(ws, t.ID); err == nil && ok {
				run.Since = l.Started
			}
		}
		t.Run = run
	}
}

func (h *Handler) afiForecastsPerTask(out *api.AfiGlance, tasks []factory.WorkstreamTask) error {
	byKey := map[[2]string]factory.WorkstreamTask{}
	for _, t := range tasks {
		byKey[[2]string{t.WS, t.ID}] = t
	}
	now := h.clock()
	for i := range out.Running {
		item := &out.Running[i]
		task, ok := byKey[[2]string{item.Workstream, item.ID}]
		if !ok {
			continue
		}
		run, found, err := h.config.Store.TaskRunOf(task.WS, task.ID)
		if err != nil {
			return err
		}
		if !found || run.Queued || run.Answered || run.Resumes != 0 {
			continue
		}
		started, err := time.Parse(time.RFC3339Nano, run.Started)
		if err != nil || started.After(now) {
			continue
		}
		done, err := h.config.Store.TaskRunTimings(task)
		if err != nil {
			return err
		}
		item.DoneBy = api.ForecastOf("run_timings", started, now, done)
		if task.DoneBy.Kind == factory.TaskByAfi && len(factory.OpenAsks(task)) == 0 && len(task.Asks) == 0 {
			asks, err := h.config.Store.TaskAskTimings(task)
			if err != nil {
				return err
			}
			item.AsksBy = api.ForecastOf("ask_timings", started, now, asks)
		}
	}
	out.LikelyNext = likelyNext(out.Running)
	return nil
}

func (h *Handler) nextAskPerTask(ws factory.OrgWorkstream, v Viewer, task factory.WorkstreamTask, now time.Time) (*api.Attention, error) {
	if task.State != factory.TaskRunning || task.DoneBy.Kind != factory.TaskByAfi {
		return nil, nil
	}
	// The task's owner (or its editors when owned by Everyone) would answer
	// its first own Ask. Stand-ins cannot answer an Ask that has not arrived.
	candidate := task
	candidate.State, candidate.Ask = factory.TaskNeeds, &factory.TaskAsk{}
	if !factory.MayAnswer(candidate, taskActor(v, ws), factory.Standin{}, now) {
		return nil, nil
	}
	run, found, err := h.config.Store.TaskRunOf(ws.ID, task.ID)
	if err != nil || !found || run.Queued || run.Answered || run.Resumes != 0 {
		return nil, err
	}
	started, err := time.Parse(time.RFC3339Nano, run.Started)
	if err != nil || started.After(now) {
		return nil, nil
	}
	samples, err := h.config.Store.TaskAskTimings(task)
	if err != nil {
		return nil, err
	}
	out := &api.Attention{WorkID: task.ID, Kind: "ask"}
	setAttentionRange(out, started, now, samples)
	return out, nil
}

func TestAfiForecastsBatchLeasesAndHistories(t *testing.T) {
	for _, cohorts := range []int{1, 4} {
		t.Run(fmt.Sprintf("%d-cohorts", cohorts), func(t *testing.T) {
			o, path := taskOrg(t, "edit")
			ws := strings.TrimPrefix(path, "/v1/workstreams/")
			for i := range cohorts {
				project := ws
				if i == 3 {
					project = o.create(t, "santosh", api.WorkstreamNew{Name: "Other project"}).ID
				}
				addForecastCohort(t, o, project, i)
			}
			const url = "/v1/afi/glance?timezone=UTC"
			oracleWriter := httptest.NewRecorder()
			var want api.AfiGlance
			before := countStoreReads(func() {
				want = glanceWithPerTaskForecasts(t, o)
			}, "TaskRunOf", "TaskRunTimings", "TaskAskTimings")
			if before["TaskRunOf"] != 16*cohorts || before["TaskRunTimings"] != 3*cohorts || before["TaskAskTimings"] != 2*cohorts {
				t.Fatalf("per-task oracle reads = %v", before)
			}
			o.h.write(oracleWriter, http.StatusOK, want)
			var got *httptest.ResponseRecorder
			after := countStoreReads(func() {
				got = identityRequest(o.h, "GET", url, "", o.tokens["santosh"], nil)
			}, "TaskRunOf", "TaskRunsOf", "TaskRunTimings", "TaskAskTimings", "TaskRunTimingCohort", "TaskAskTimingCohort")
			if got.Code != http.StatusOK || got.Body.String() != oracleWriter.Body.String() {
				t.Fatalf("glance = %d %s, want %s", got.Code, got.Body, oracleWriter.Body)
			}
			expect := map[string]int{"TaskRunOf": 0, "TaskRunsOf": 1, "TaskRunTimings": 0, "TaskAskTimings": 0, "TaskRunTimingCohort": cohorts, "TaskAskTimingCohort": cohorts}
			if !reflect.DeepEqual(after, expect) {
				t.Fatalf("glance reads = %v, want %v", after, expect)
			}

			var reply api.AfiGlance
			if err := json.Unmarshal(got.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			for _, item := range reply.Running {
				_, label, _ := strings.Cut(item.ID, "-")
				switch label {
				case "self":
					if item.Run == nil || item.Run.Since != o.now.Format(time.RFC3339Nano) ||
						item.SpendUSD == nil || *item.SpendUSD != 0.42 ||
						item.DoneBy == nil || item.DoneBy.Basis.N != 32 || item.AsksBy == nil || item.AsksBy.Basis.N != 32 ||
						item.DoneBy.Latest == item.AsksBy.Latest {
						t.Fatalf("self at the start boundary = %+v", item)
					}
				case "normal":
					if item.DoneBy == nil || item.AsksBy == nil {
						t.Fatalf("fresh run = %+v", item)
					}
				case "previous-ask":
					if item.DoneBy == nil || item.AsksBy != nil {
						t.Fatalf("run with an ask = %+v", item)
					}
				default:
					if item.DoneBy != nil || item.AsksBy != nil {
						t.Fatalf("ineligible run = %+v", item)
					}
				}
			}
			attentionCohorts := min(cohorts, 3)
			assertBatchedAttention(t, o, ws, path, attentionCohorts)
			assertBatchRunFacts(t, o, path, attentionCohorts)
		})
	}
}

// The fixture has no job overlays or order titles, so its kept records and
// the original per-task lease and timing readers reconstruct the reply.
func glanceWithPerTaskForecasts(t *testing.T, o *wsOrg) api.AfiGlance {
	t.Helper()
	projects, err := o.st.Workstreams()
	if err != nil {
		t.Fatal(err)
	}
	var all []factory.WorkstreamTask
	for ws := range projects {
		tasks, err := o.st.WorkstreamTasks(ws)
		if err != nil {
			t.Fatal(err)
		}
		for i := range tasks {
			if strings.HasSuffix(tasks[i].ID, "-self") {
				spent := 0.42
				tasks[i].SpendUSD = &spent
			}
		}
		o.h.fillRunsPerTask(ws, tasks)
		all = append(all, tasks...)
	}
	out := afiGlanceOf("santosh", o.now, time.UTC, all, nil)
	if err := o.h.afiForecastsPerTask(&out, all); err != nil {
		t.Fatal(err)
	}
	out.You.Name = o.h.afiPersonName("santosh")
	return out
}

func assertBatchedAttention(t *testing.T, o *wsOrg, wsID, path string, cohorts int) {
	t.Helper()
	ws, _, err := o.st.Workstream(wsID)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := o.st.WorkstreamTasks(wsID)
	if err != nil {
		t.Fatal(err)
	}
	url := path + "/next-attention"
	r := authRequest(httptest.NewRequest("GET", url, nil))
	r.Header.Set("Authorization", "Bearer "+o.tokens["santosh"])
	w := httptest.NewRecorder()
	v, err := o.h.wsViewer(r)
	if err != nil {
		t.Fatal(err)
	}
	var want api.AttentionResult
	before := countStoreReads(func() {
		for _, task := range tasks {
			a, err := o.h.nextAskPerTask(ws, v, task, o.now)
			if err != nil {
				t.Fatal(err)
			}
			if a != nil && earlierAttention(a, want.Next) {
				want.Next = a
			}
		}
	}, "TaskRunOf", "TaskAskTimings")
	if before["TaskRunOf"] != 8*cohorts || before["TaskAskTimings"] != 3*cohorts || want.Next == nil {
		t.Fatalf("per-task attention reads = %v, result = %+v", before, want)
	}
	o.h.write(w, http.StatusOK, want)
	var got *httptest.ResponseRecorder
	after := countStoreReads(func() {
		got = identityRequest(o.h, "GET", url, "", o.tokens["santosh"], nil)
	}, "TaskRunOf", "TaskRunsOf", "TaskAskTimings", "TaskAskTimingCohort")
	if got.Code != http.StatusOK || got.Body.String() != w.Body.String() {
		t.Fatalf("attention = %d %s, want %s", got.Code, got.Body, w.Body)
	}
	expect := map[string]int{"TaskRunOf": 0, "TaskRunsOf": 1, "TaskAskTimings": 0, "TaskAskTimingCohort": cohorts}
	if !reflect.DeepEqual(after, expect) {
		t.Fatalf("attention reads = %v, want %v", after, expect)
	}
}

func assertBatchRunFacts(t *testing.T, o *wsOrg, path string, cohorts int) {
	t.Helper()
	var tasks []api.WorkstreamTask
	counts := countStoreReads(func() {
		tasks = o.tasks(t, "santosh", path)
	}, "TaskRunOf", "TaskRunsOf")
	if counts["TaskRunOf"] != 0 || counts["TaskRunsOf"] != 1 {
		t.Fatalf("task list lease reads = %v", counts)
	}
	var queued int
	for _, task := range tasks {
		if !strings.HasSuffix(task.ID, "-queued") {
			continue
		}
		queued++
		if task.Queue == nil || task.Queue.Place != queued || task.Run == nil || !task.Run.Live ||
			task.Run.Since != o.now.Add(-time.Minute).Format(time.RFC3339Nano) {
			t.Fatalf("queued task = %+v", task)
		}
	}
	if queued != cohorts {
		t.Fatalf("got %d queued tasks, want %d", queued, cohorts)
	}
}

func addForecastCohort(t *testing.T, o *wsOrg, ws string, i int) {
	t.Helper()
	stamp := func(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }
	owner := factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "santosh"}
	task := func(label, state string) factory.WorkstreamTask {
		return factory.WorkstreamTask{WS: ws, ID: fmt.Sprintf("t%d-%s", i, label), Title: label, Rev: 1, State: state,
			DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}, Owner: owner,
			CameFrom: factory.TaskCameFrom{OrderID: fmt.Sprintf("order-%d", i)}, UpdatedAt: stamp(o.now)}
	}
	run := func(task factory.WorkstreamTask, start string) store.TaskRun {
		return store.TaskRun{WS: task.WS, Task: task.ID, Owner: "fixture", Starter: owner.ID, Started: start, Beat: stamp(o.now)}
	}
	// The latest timing belongs to the live task itself. An extreme sample
	// makes using that row by mistake visible in the attention range.
	for j := range 36 {
		sample := task(fmt.Sprintf("sample-%02d", j), factory.TaskDone)
		at := o.now.Add(-time.Duration(30-j/2) * time.Minute)
		duration := (time.Duration(j) + 1) * time.Minute
		if j == 35 {
			sample = task("self", factory.TaskDone)
			at, duration = o.now.Add(-time.Minute), 100*time.Hour
		}
		lease := run(sample, stamp(at.Add(-duration)))
		if err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error {
			if err := w.Put(sample, 0); err != nil {
				return err
			}
			if err := w.PutRun(lease); err != nil {
				return err
			}
			return w.ObserveTaskAsk(sample, at)
		}); err != nil {
			t.Fatal(err)
		}
		if err := o.st.ObserveTaskRunEnd(ws, sample.ID, lease.Owner, at.Add(duration)); err != nil {
			t.Fatal(err)
		}
	}
	for _, label := range []string{"self", "normal", "previous-ask", "queued", "resumed", "answered", "future", "invalid"} {
		active := task(label, factory.TaskRunning)
		lease := run(active, stamp(o.now.Add(-time.Minute)))
		rev := 0
		switch label {
		case "self":
			rev, active.Rev, lease.Started = 1, 2, stamp(o.now)
			spend := o.h.taskWorkSpentFile(taskRunKey{ws, active.ID})
			if err := os.MkdirAll(filepath.Dir(spend), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(spend, []byte("0.42"), 0o600); err != nil {
				t.Fatal(err)
			}
		case "previous-ask":
			active.Asks = []factory.TaskAsk{{ID: "an-ask", LaterUntil: stamp(o.now.Add(time.Hour))}}
		case "queued":
			lease.Queued = true
			d := &o.h.agentDesk
			d.mu.Lock()
			d.enqueueLocked(pendingRun{key: taskRunKey{ws, active.ID}})
			d.mu.Unlock()
		case "resumed":
			lease.Resumes = 1
		case "answered":
			lease.Answered = true
		case "future":
			lease.Started = stamp(o.now.Add(time.Second))
		case "invalid":
			lease.Started = "unparseable"
		}
		if err := o.st.EditWorkstreamTasks(func(w store.TaskWrite) error {
			if err := w.Put(active, rev); err != nil {
				return err
			}
			return w.PutRun(lease)
		}); err != nil {
			t.Fatal(err)
		}
	}
}
