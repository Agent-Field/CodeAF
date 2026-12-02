package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── project.agent_pause: pause and resume a project agent's future work ────
//
//	project.agent_pause {connection, id, rev?, paused?} -> ProjectAgentPause
//	  GET /v1/workstreams/{id}/agent-pause            (no rev, no paused: read)
//	  PUT /v1/workstreams/{id}/agent-pause  If-Match: rev  {paused}
//
// While paused, no task run, agent turn or standing-order run starts in the
// project; work already running goes on until it ends or is stopped. Only
// the person who looks after the project pauses or resumes it.

// FeatureProjectAgentPause is the hello word for project.agent_pause.
const FeatureProjectAgentPause = "project_agent_pause"

type projectAgentPauseParams struct {
	OrgWorkstreamParams
	Rev    *int  `json:"rev"`
	Paused *bool `json:"paused"`
}

func init() {
	work2Features = append(work2Features, FeatureProjectAgentPause)
	const name = "project.agent_pause"
	methods[name] = orgMethod[projectAgentPauseParams, api.ProjectAgentPause](name, func(p projectAgentPauseParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		path += "/agent-pause"
		if p.Rev == nil && p.Paused == nil {
			return OrgRequest{Method: http.MethodGet, Path: path}, nil
		}
		if p.Rev == nil || p.Paused == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "rev and paused are both required to change it")
		}
		rev, err := orgRev(*p.Rev, false)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodPut, Path: path, IfMatch: rev, Body: map[string]bool{"paused": *p.Paused}}, nil
	})
}
