package serve

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ── STOP THE PLAN (E2) ─────────────────────────────────────────────────────
//
// One write stops every running task of a plan the way Stop stops one (its
// owner, or whoever looks after the workstream; a run waiting in the queue
// leaves it) and holds the plan: its up-next tasks stay up next and none
// starts by itself, whatever its own word or the plan's consent says, until a
// person starts the plan again (Start all on its group lifts the hold and
// starts again the work the stop stopped). It is
// all or nothing: a running task the caller may not stop refuses the whole
// write. A second stop changes nothing and answers the hold as it stands. A
// Factory job of the plan is stopped at the Factory, by its own door, and is
// left running here; a task paused on its Ask is not running and is left for
// its answer, which is a person's own act.

// planStopLine is the thread's line on a held task when its plan is stopped.
const planStopLine = "Plan stopped by %s: waits for the plan's Start"

func (h *Handler) planRunRoutes() {
	h.route("/v1/workstreams/{id}/tasks/stop_plan", map[string]http.HandlerFunc{http.MethodPost: h.stopPlan})
	h.route("/v1/workstreams/{id}/tasks/runs", map[string]http.HandlerFunc{http.MethodGet: h.planRuns})
	h.route("/v1/workstreams/{id}/tasks/{tid}/runs", map[string]http.HandlerFunc{http.MethodGet: h.taskRuns})
	h.route("/v1/tasks/start_ready", map[string]http.HandlerFunc{http.MethodPost: h.startReady})
}

func (h *Handler) stopPlan(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	var body api.TasksStopPlan
	if !h.decode(w, r, &body, false) {
		return
	}
	group := strings.TrimSpace(body.Group)
	if group == "" {
		h.fail(w, http.StatusUnprocessableEntity, "stop the plan names its group")
		return
	}
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) {
		return
	}
	now := h.clock().UTC()
	stamp := now.Format(factory.RunTimeLayout)
	actor, by := taskActor(v, ws), h.taskBy(r, v)
	who := factory.PersonRef{ID: v.Handle, Name: h.personNames()(v.Handle)}
	out := api.PlanStop{Group: group, Stopped: []api.WorkstreamTask{}, Held: []string{}}
	var changed []factory.WorkstreamTask
	made := false
	err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		out.Stopped, out.Held, changed = []api.WorkstreamTask{}, []string{}, nil
		all, err := readTasksIn(tw, ws, jobs)
		if err != nil {
			return err
		}
		var plan []factory.WorkstreamTask
		for _, t := range all {
			if t.Group != nil && t.Group.ID == group && t.ArchivedAt == "" {
				plan = append(plan, t)
			}
		}
		if len(plan) == 0 {
			return store.ErrTaskGone
		}
		stopped := factory.TaskStopped
		for _, t := range plan {
			if t.State != factory.TaskRunning {
				continue
			}
			if _, job := factory.IsJobTask(t.ID); job {
				// A Factory job stops at the Factory, by its own door.
				continue
			}
			ch, err := factory.ApplyPatch(t, factory.TaskPatch{State: &stopped}, actor, by, all, h.newTaskID("te_"), now)
			if err != nil {
				return err
			}
			if err := keepTask(tw, ch.Task, t.Rev); err != nil {
				return err
			}
			if err := tw.Append(ws.ID, ch.Events...); err != nil {
				return err
			}
			out.Stopped = append(out.Stopped, ch.Task)
		}
		ids := make([]string, 0, len(out.Stopped))
		for _, t := range out.Stopped {
			ids = append(ids, t.ID)
		}
		hold, fresh, err := tw.HoldPlan(ws.ID, group, factory.TaskPlanStop{By: who, At: stamp, Stopped: ids})
		if err != nil {
			return err
		}
		made = fresh
		out.StoppedBy, out.At = hold.By, hold.At
		for _, t := range plan {
			if t.State != factory.TaskUpNext {
				continue
			}
			out.Held = append(out.Held, t.ID)
			if fresh {
				changed = append(changed, t)
				if err := tw.Append(ws.ID, factory.WorkstreamTaskEvent{ID: h.newTaskID("te_")(), Task: t.ID, At: now.Format(time.RFC3339Nano), By: by,
					Kind: factory.TaskEventState, Text: fmt.Sprintf(planStopLine, who.Name)}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if h.taskRefused(w, err) {
		return
	}
	for _, t := range out.Stopped {
		h.stopTaskTurn(ws.ID, t.ID)
	}
	if made || len(out.Stopped) > 0 {
		h.recordWorkstream(r, ws.ID, "stopped plan", group)
		h.publishTasks(ws, h.orgActor(r), append(append([]factory.WorkstreamTask{}, out.Stopped...), changed...)...)
	}
	nameTasks(h.personNames(), out.Stopped)
	out.Stopped = tasksForClient(r, out.Stopped)
	h.write(w, http.StatusOK, out)
}

// fillPlanHolds writes each held plan's stop onto ws's tasks; a failed read
// leaves them as they are, so the list still arrives.
func (h *Handler) fillPlanHolds(ws string, all []factory.WorkstreamTask) {
	holds, err := h.config.Store.PlanHolds(ws)
	if err != nil {
		return
	}
	store.FillPlanHolds(holds, all)
}
