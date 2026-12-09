package serve

import (
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// Existing app clients understand crew as an agent with the crew flag. The
// modern HTTP shape exposes its own kind and id without changing storage.
func (h *Handler) taskForClient(r *http.Request, task factory.WorkstreamTask) factory.WorkstreamTask {
	if r.UserAgent() == "codeaf-app" && r.Header.Get(api.TaskCrewDoerHeader) != "1" && task.DoneBy.Kind == factory.TaskByCrew {
		task.DoneBy = factory.TaskDoneBy{Kind: factory.TaskByAgent, AgentID: task.DoneBy.CrewID, Name: task.DoneBy.Name, Crew: true}
	}
	return h.taskForViewer(r, task)
}

// taskForViewer filters related work without changing the caller's doer shape.
func (h *Handler) taskForViewer(r *http.Request, task factory.WorkstreamTask) factory.WorkstreamTask {
	if h.mode() != api.FactorySolo {
		r = h.withJobSight(r)
		unreadable := func(id string) bool {
			job, ok := factory.IsJobTask(id)
			return ok && !h.jobIDReadable(r, job)
		}
		waits := slices.DeleteFunc(slices.Clone(task.WaitingOn), unreadable)
		if unreadable(task.Parent) {
			task.Parent = ""
		}
		if task.Brief != nil {
			brief := *task.Brief
			brief.Inputs = slices.DeleteFunc(slices.Clone(brief.Inputs), func(in factory.TaskBriefInput) bool { return in.Kind == factory.TaskInputTask && unreadable(in.ID) })
			task.Brief = &brief
		}
		if len(waits) != len(task.WaitingOn) && task.State == factory.TaskUpNext && task.StateReason == "" {
			task.StateReason = waitingForOtherWork
		}
		task.WaitingOn = waits
		var decisions []factory.WorkstreamDecision
		loaded := false
		unreadableAsk := func(ask factory.TaskAsk) bool {
			if ask.Against == nil {
				return false
			}
			if !loaded {
				if h.config.Store != nil {
					ws, _, _ := h.config.Store.Workstream(task.WS)
					decisions = ws.Decisions
				}
				loaded = true
			}
			for _, d := range decisions {
				if d.ID == ask.Against.Decision {
					return d.From != nil && unreadable(d.From.Task)
				}
			}
			// A retained conflict without its source is only shown to full readers.
			return !h.allJobsReadable(r)
		}
		if task.Ask != nil && unreadableAsk(*task.Ask) {
			task.Ask = nil
		}
		task.Asks = slices.DeleteFunc(slices.Clone(task.Asks), unreadableAsk)
		task.Undoable = slices.DeleteFunc(slices.Clone(task.Undoable), func(answer factory.TaskAnswered) bool { return unreadableAsk(answer.Ask) })
		if task.ForYou != nil {
			forYou := *task.ForYou
			forYou.Last = h.taskEventForClient(r, forYou.Last)
			task.ForYou = &forYou
		}
		if task.FollowUpdates != nil {
			updates := *task.FollowUpdates
			updates.Last = h.taskEventForClient(r, updates.Last)
			task.FollowUpdates = &updates
		}
	}
	return task
}

func (h *Handler) tasksForClient(r *http.Request, tasks []factory.WorkstreamTask) []factory.WorkstreamTask {
	r = h.withJobSight(r)
	for i, task := range tasks {
		tasks[i] = h.taskForClient(r, task)
	}
	return tasks
}

// These state recorders embed dependency titles or decision words without a
// source id. Partial readers keep the state change without that context.
var taskEventContext = []struct{ prefix, text string }{
	{"No longer waiting: “", "No longer waiting on other work."},
	{"Up next: waits for ", "Up next: waiting for other work before it starts."},
	{"Waiting again: ", waitingForOtherWork},
	{"Waiting restored: “", "Waiting restored: waiting for other work."},
	{"Paused: this goes against “", "Paused: a decision needs an answer."},
}

func (h *Handler) taskEventForClient(r *http.Request, event factory.WorkstreamTaskEvent) factory.WorkstreamTaskEvent {
	if event.Kind != factory.TaskEventState {
		return event
	}
	for _, context := range taskEventContext {
		if strings.HasPrefix(event.Text, context.prefix) {
			if !h.allJobsReadable(r) {
				event.Text = context.text
			}
			break
		}
	}
	return event
}

func (h *Handler) taskEventsForClient(r *http.Request, events []factory.WorkstreamTaskEvent) []factory.WorkstreamTaskEvent {
	r = h.withJobSight(r)
	out := slices.Clone(events)
	for i, event := range out {
		out[i] = h.taskEventForClient(r, event)
	}
	return out
}
