package serve

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// errJobFromTaskGone is a from_task that names no task of the workstream.
var errJobFromTaskGone = errors.New("that task is not in this workstream")

// jobFromTaskRefused checks body.FromTask before the job exists: it names a
// task of the job's workstream that the caller may hand to the Factory
// ([factory.CheckHandToJob]). true is a refusal, written.
func (h *Handler) jobFromTaskRefused(w http.ResponseWriter, body api.NewJob, home factory.OrgWorkstream, v Viewer) bool {
	from := strings.TrimSpace(body.FromTask)
	if from == "" {
		return false
	}
	if home.ID == "" {
		h.fail(w, http.StatusUnprocessableEntity, "from_task needs the task's workstream")
		return true
	}
	kept, err := h.config.Store.WorkstreamTasks(home.ID)
	if h.failed(w, err) {
		return true
	}
	hidden, err := h.config.Store.HiddenTaskIDs(home.ID)
	if h.failed(w, err) {
		return true
	}
	t, found := findTask(kept, from)
	if !found || hidden[from] {
		h.fail(w, http.StatusNotFound, errJobFromTaskGone.Error())
		return true
	}
	return h.handRefused(w, factory.CheckHandToJob(t, taskActor(v, home), h.handReviewed(t, home)))
}

// handReviewed is whether Afi's work on t waits for the task owner to accept it in
// home.
func (h *Handler) handReviewed(t factory.WorkstreamTask, home factory.OrgWorkstream) bool {
	return factory.ReviewsAgentWork(t, home.RulesOrDefault(), len(h.wsPeopleNames(home)))
}

// handRefused writes a hand-over refusal: a task that runs or is done is a
// conflict, the rest as any task change.
func (h *Handler) handRefused(w http.ResponseWriter, err error) bool {
	if errors.Is(err, factory.ErrTaskBusyForJob) {
		h.fail(w, http.StatusConflict, err.Error())
		return true
	}
	return h.taskRefused(w, err)
}

// handTaskToJob hands task from of home to job, which was just made and
// joined home: in one write the task's thread moves onto the job's task, the
// job's task keeps what a person set on the task, and what waited on the task
// waits on the job. It is checked again under the write, so a task that
// started in between keeps running and the job stays as made.
func (h *Handler) handTaskToJob(r *http.Request, home factory.OrgWorkstream, v Viewer, from string, job int) error {
	jobs, err := h.workstreamJobs(r, home)
	if err != nil {
		return err
	}
	// Read before the write: the project's people, for whether Afi's work on
	// the task waits for the task owner to accept it.
	people := len(h.wsPeopleNames(home))
	reviewed := func(t factory.WorkstreamTask) bool { return factory.ReviewsAgentWork(t, home.RulesOrDefault(), people) }
	var changed []factory.WorkstreamTask
	err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		all, err := readTasksIn(tw, home, jobs)
		if err != nil {
			return err
		}
		t, found := findTask(all, from)
		if !found {
			return store.ErrTaskGone
		}
		if err := factory.CheckHandToJob(t, taskActor(v, home), reviewed(t)); err != nil {
			return err
		}
		overlay, rewait, line := factory.HandToJob(t, job, all, h.taskBy(r, v), h.newTaskID("te_"), h.clock())
		if err := tw.HandToJob(home.ID, t.ID, overlay.ID); err != nil {
			return err
		}
		if err := tw.Put(overlay, 0); err != nil {
			return err
		}
		for _, o := range rewait {
			if err := keepTask(tw, o, o.Rev-1); err != nil {
				return err
			}
		}
		changed = append([]factory.WorkstreamTask{overlay}, rewait...)
		return tw.Append(home.ID, line)
	})
	if err != nil {
		return err
	}
	h.publishTasks(home, v.Handle, changed...)
	return nil
}
