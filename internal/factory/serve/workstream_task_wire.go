package serve

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// Existing app clients understand crew as an agent with the crew flag. The
// modern HTTP shape exposes its own kind and id without changing storage.
func taskForClient(r *http.Request, task factory.WorkstreamTask) factory.WorkstreamTask {
	if r.UserAgent() == "codeaf-app" && r.Header.Get(api.TaskCrewDoerHeader) != "1" && task.DoneBy.Kind == factory.TaskByCrew {
		task.DoneBy = factory.TaskDoneBy{Kind: factory.TaskByAgent, AgentID: task.DoneBy.CrewID, Name: task.DoneBy.Name, Crew: true}
	}
	return task
}

func tasksForClient(r *http.Request, tasks []factory.WorkstreamTask) []factory.WorkstreamTask {
	for i, task := range tasks {
		tasks[i] = taskForClient(r, task)
	}
	return tasks
}
