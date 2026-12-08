package serve

import (
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A TASK'S RUNS, KEPT AND READ (E3) ──────────────────────────────────────
//
// Each run an agent does on a task here (Afi, a named agent or crew, a chat's
// agent) is a row (store.OpenTaskRunRecord): opened when it is launched,
// closed when it ends with the task's state then, the steps it took and what
// the run's metering says it spent. A run a restart cut off, or that stopped
// reporting, is closed by the sweep that settles its task. While a run goes,
// a read takes its steps, spend and last activity from the run itself, so a
// reader can show elapsed time and tell a run that has gone quiet.

// openRunRecord keeps the run turn on task as started at started.
func (h *Handler) openRunRecord(key taskRunKey, turn string, task factory.WorkstreamTask, starter string, started time.Time) {
	if h.config.Store == nil {
		return
	}
	r := factory.TaskRunRecord{ID: turn, WS: key.ws, Task: key.task, Doer: task.DoneBy, StartedBy: starter,
		StartedAt: started.UTC().Format(factory.RunTimeLayout)}
	if task.Group != nil {
		r.Group = task.Group.ID
	}
	_ = h.config.Store.OpenTaskRunRecord(r)
}

// closeRunRecord closes the run turn on key's task once the task is settled:
// its outcome is the task's state, or factory.RunContinued while the task
// still says running (another run carries it on). A server that is closing
// leaves the row open for the sweep after the restart.
func (h *Handler) closeRunRecord(key taskRunKey, turn string, watch *runWatch, spent float64) {
	st := h.config.Store
	d := &h.agentDesk
	d.mu.Lock()
	closing := d.ctx == nil || d.ctx.Err() != nil
	d.mu.Unlock()
	if st == nil || closing {
		return
	}
	_, steps, usd := watch.facts()
	usd = roundUSD(math.Max(usd, spent))
	outcome := factory.TaskStopped
	if tasks, err := st.WorkstreamTasks(key.ws); err == nil {
		if t, ok := findTask(tasks, key.task); ok {
			outcome = t.State
			if t.State == factory.TaskRunning {
				outcome = factory.RunContinued
			}
		}
	}
	end := h.clock().UTC()
	activity := watch.lastActivity()
	if activity.IsZero() || activity.After(end) {
		activity = end
	}
	_ = st.CloseTaskRunRecord(key.ws, turn, end.Format(factory.RunTimeLayout), outcome, steps, usd, activity.Format(factory.RunTimeLayout))
}

// closeCutRunRecords closes what is still open of task's runs in ws, as
// outcome, at the run's last sign of life, spent at least usd.
func (h *Handler) closeCutRunRecords(ws, task, outcome string, usd float64, last time.Time) {
	if h.config.Store == nil {
		return
	}
	if last.IsZero() {
		last = h.clock()
	}
	_ = h.config.Store.CloseOpenTaskRunRecords(ws, task, outcome, roundUSD(usd), last.UTC().Format(factory.RunTimeLayout))
}

func roundUSD(usd float64) float64 { return math.Round(usd*10000) / 10000 }

// liveRunFacts writes onto each open run of ws what its run in this server
// has done so far.
func (h *Handler) liveRunFacts(ws string, runs []factory.TaskRunRecord) {
	d := &h.agentDesk
	for i := range runs {
		r := &runs[i]
		if r.EndedAt != "" {
			continue
		}
		d.mu.Lock()
		watch := d.watch[taskRunKey{ws, r.Task}]
		d.mu.Unlock()
		if watch == nil {
			continue
		}
		_, steps, usd := watch.facts()
		r.Steps, r.USD = max(r.Steps, steps), roundUSD(math.Max(r.USD, usd))
		if at := watch.lastActivity(); !at.IsZero() {
			r.LastActivityAt = at.UTC().Format(factory.RunTimeLayout)
		}
	}
}

// taskRuns is GET /v1/workstreams/{id}/tasks/{tid}/runs: the task's runs,
// newest first, for anyone who can see the workstream.
func (h *Handler) taskRuns(w http.ResponseWriter, r *http.Request) {
	ws, _, t, _, ok := h.oneTask(w, r)
	if !ok {
		return
	}
	runs, err := h.config.Store.TaskRunRecords(ws.ID, t.ID)
	if h.failed(w, err) {
		return
	}
	h.liveRunFacts(ws.ID, runs)
	h.write(w, http.StatusOK, api.TaskRuns{Runs: runs})
}

// planRuns is GET /v1/workstreams/{id}/tasks/runs?group=: the runs of the
// plan's tasks, newest first, for anyone who can see the workstream.
func (h *Handler) planRuns(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	group := strings.TrimSpace(r.URL.Query().Get("group"))
	if group == "" {
		h.fail(w, http.StatusUnprocessableEntity, "a plan's runs name its group")
		return
	}
	runs, err := h.config.Store.PlanRunRecords(ws.ID, group)
	if h.failed(w, err) {
		return
	}
	h.liveRunFacts(ws.ID, runs)
	h.write(w, http.StatusOK, api.TaskRuns{Runs: runs})
}
