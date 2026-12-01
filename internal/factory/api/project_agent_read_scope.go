package api

import "github.com/Agent-Field/codeaf/internal/factory"

type ProjectAgentReadScope struct {
	Rev       int                     `json:"rev"`
	Scope     *factory.AgentReadScope `json:"scope"`
	Inherited bool                    `json:"inherited"`
}
