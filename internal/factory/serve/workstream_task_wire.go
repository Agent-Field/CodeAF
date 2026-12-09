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

// Retained dependency updates name tasks by title rather than by source id.
// A partial reader gets the state change without those historical titles.
func (h *Handler) taskEventForClient(r *http.Request, event factory.WorkstreamTaskEvent) factory.WorkstreamTaskEvent {
	if event.Kind != factory.TaskEventState {
		return event
	}
	text := ""
	switch {
	case strings.HasPrefix(event.Text, "No longer waiting: “"):
		text = "No longer waiting on other work."
	case strings.HasPrefix(event.Text, "Up next: waits for "):
		text = "Up next: waiting for other work before it starts."
	case strings.HasPrefix(event.Text, "Waiting again: "):
		text = waitingForOtherWork
	}
	if text != "" && !h.allJobsReadable(r) {
		event.Text = text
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
