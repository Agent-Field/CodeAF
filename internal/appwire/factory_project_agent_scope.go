package appwire

import (
	"encoding/json"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureProjectAgentReadScope = "project_agent_read_scope"

// ProjectTaskContextRef names a project, using the engine's existing
// organization sign-in. It contains no page text or credentials.
type ProjectTaskContextRef struct {
	Connection     string `json:"connection"`
	WorkstreamID   string `json:"workstream_id"`
	ExpectedSigner string `json:"expected_signer,omitempty"`
}

func (p ProjectTaskContextRef) Request() (string, OrgRequest, error) {
	connection, err := orgSegment("connection", p.Connection)
	if err != nil {
		return "", OrgRequest{}, err
	}
	if p.ExpectedSigner != "" {
		if _, err := orgSegment("expected signer", p.ExpectedSigner); err != nil {
			return "", OrgRequest{}, err
		}
	}
	req, err := projectTaskContextRequest(p.WorkstreamID)
	return connection, req, err
}

func projectTaskContextRequest(id string) (OrgRequest, error) {
	path, err := orgWorkstreamPath(id)
	return OrgRequest{Method: http.MethodGet, Path: path + "/task-context"}, err
}

type projectAgentScopeParams struct {
	OrgWorkstreamParams
	Rev   *int            `json:"rev"`
	Scope json.RawMessage `json:"scope"`
}

func init() {
	const taskContext = "project.task_context"
	methods[taskContext] = orgMethod[OrgWorkstreamParams, api.ProjectTaskContext](taskContext, func(p OrgWorkstreamParams) (OrgRequest, error) {
		return projectTaskContextRequest(p.ID)
	})
	const name = "project.agent_read_scope"
	methods[name] = orgMethod[projectAgentScopeParams, api.ProjectAgentReadScope](name, func(p projectAgentScopeParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		path += "/agent-read-scope"
		if p.Rev == nil && len(p.Scope) == 0 {
			return OrgRequest{Method: http.MethodGet, Path: path}, nil
		}
		if p.Rev == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "rev is required")
		}
		rev, err := orgRev(*p.Rev, false)
		if err != nil {
			return OrgRequest{}, err
		}
		var scope *factory.AgentReadScope
		if json.Unmarshal(p.Scope, &scope) != nil {
			return OrgRequest{}, Errorf(CodeBadParams, "scope must be an allowlist object or null")
		}
		body := struct {
			Scope *factory.AgentReadScope `json:"scope"`
		}{scope}
		return OrgRequest{Method: http.MethodPut, Path: path, IfMatch: rev, Body: body}, nil
	})
}
