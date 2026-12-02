package appwire

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// Organization task and project actions. Each task action takes connection,
// ws, and id. A revision-guarded write also takes the task rev, including
// zero for a Factory task that has no overlay yet.
//
//	workstream.tasks.follow     on           -> {following}  PUT  /v1/workstreams/{ws}/tasks/{id}/follow
//	workstream.tasks.transfer   rev, owner_id  -> OrgTask     POST /v1/workstreams/{ws}/tasks/{id}/transfer
//	workstream.tasks.transition rev, state, reason? -> OrgTask POST /v1/workstreams/{ws}/tasks/{id}/transition
//	project.move                id, rev, parent -> OrgWorkstream PATCH /v1/workstreams/{id}
//
// Task reads can include following for the viewer and spend_usd for recorded
// task spend. The transition route accepts wont_do. The empty parent moves a
// project back to the top level.
const (
	FeatureWorkstreamTaskFollow   = "workstream_task_follow"
	FeatureWorkstreamTaskTransfer = "workstream_task_transfer"
	FeatureWorkstreamTaskWontDo   = "workstream_task_wont_do"
	FeatureWorkstreamTaskSpend    = "workstream_task_spend"
	FeatureProjectMove            = "project_move"
	// FeatureWorkstreamTaskAskFiles says an Ask may carry files (what it is
	// about) and each option a picture, both workstream file ids.
	FeatureWorkstreamTaskAskFiles = "workstream_task_ask_files"
	// FeatureWorkstreamTaskSubtasks says a task create takes parent, every
	// task carries parent, and a one-task read carries subtasks.
	FeatureWorkstreamTaskSubtasks = "workstream_task_subtasks"
	// FeatureWorkstreamTaskAskQuote says an Ask may carry quote: the words it
	// came from, who said them and where.
	FeatureWorkstreamTaskAskQuote = "workstream_task_ask_quote"
	// FeatureWorkstreamReviewOn says a workstream carries review_on and
	// factory.org_workstream_update sets it.
	FeatureWorkstreamReviewOn = "workstream_review_on"
	// FeatureWorkstreamAgentSees says a workstream agent read carries sees:
	// what the agent reads and what is out of its reach.
	FeatureWorkstreamAgentSees = "workstream_agent_sees"
	// FeatureWorkstreamTaskArchive: factory.org_workstream_task_update takes
	// archived true|false on a finished task, by its owner; reads carry
	// archived_at.
	FeatureWorkstreamTaskArchive = "workstream_task_archive"
	// FeatureWorkstreamTaskArchivePersonal: this engine's desk keeps its own
	// tasks (crates/workstreams), whose update takes archived true|false on a
	// finished task, by its owner.
	FeatureWorkstreamTaskArchivePersonal = "workstream_task_archive_personal"
)

type orgTaskActionParams struct {
	OrgConn
	WS  string `json:"ws"`
	ID  string `json:"id"`
	Rev *int   `json:"rev"`
}

func (p orgTaskActionParams) request(action string, body any) (OrgRequest, error) {
	path, err := orgTaskPath(p.WS, p.ID)
	if err != nil {
		return OrgRequest{}, err
	}
	if p.Rev == nil || *p.Rev < 0 {
		return OrgRequest{}, Errorf(CodeBadParams, "rev is required: the rev the task was read at")
	}
	rev, err := orgRev(*p.Rev, true)
	return OrgRequest{Method: http.MethodPost, Path: path + "/" + action, Body: body, IfMatch: rev, TaskCrewDoer: true}, err
}

type orgTaskFollowParams struct {
	OrgTaskParams
	api.TaskFollow
}

type orgTaskTransferParams struct {
	orgTaskActionParams
	api.TaskTransfer
}

type orgTaskTransitionParams struct {
	orgTaskActionParams
	api.TaskTransition
}

type orgProjectMoveParams struct {
	OrgConn
	ID     string  `json:"id"`
	Rev    int     `json:"rev"`
	Parent *string `json:"parent"`
}

func init() {
	const follow = "workstream.tasks.follow"
	methods[follow] = orgMethod[orgTaskFollowParams, api.TaskFollowState](follow, func(p orgTaskFollowParams) (OrgRequest, error) {
		path, err := orgTaskPath(p.WS, p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.On == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "on is required")
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/follow", Body: p.TaskFollow}, nil
	})

	const transfer = "workstream.tasks.transfer"
	methods[transfer] = orgMethod[orgTaskTransferParams, OrgTask](transfer, func(p orgTaskTransferParams) (OrgRequest, error) {
		if strings.TrimSpace(p.OwnerID) == "" {
			return OrgRequest{}, Errorf(CodeBadParams, "owner_id is required")
		}
		return p.request("transfer", p.TaskTransfer)
	})

	const transition = "workstream.tasks.transition"
	methods[transition] = orgMethod[orgTaskTransitionParams, OrgTask](transition, func(p orgTaskTransitionParams) (OrgRequest, error) {
		if p.State != factory.TaskWontDo {
			return OrgRequest{}, Errorf(CodeBadParams, "transition requires state wont_do")
		}
		if len(p.Reason) > orgTaskMost {
			return OrgRequest{}, Errorf(CodeBadParams, "reason is at most 16384 bytes")
		}
		return p.request("transition", p.TaskTransition)
	})

	const move = "project.move"
	methods[move] = filled(orgMethod[orgProjectMoveParams, OrgWorkstream](move, func(p orgProjectMoveParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgRev(p.Rev, false)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Parent == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "parent is required")
		}
		return OrgRequest{Method: http.MethodPatch, Path: path, Body: OrgWorkstreamPatch{Parent: p.Parent}, IfMatch: rev}, nil
	}), func(ws *OrgWorkstream) { ws.fill() })
}
