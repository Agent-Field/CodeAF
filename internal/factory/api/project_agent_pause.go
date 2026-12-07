package api

import "github.com/Agent-Field/codeaf/internal/factory"

// ProjectAgentPause is whether a project's agent is paused, at the
// workstream's rev.
type ProjectAgentPause struct {
	Rev    int                 `json:"rev"`
	Paused bool                `json:"paused"`
	Pause  *factory.AgentPause `json:"pause,omitempty"`
}
