package appwire

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A CODING CHAT FILED IN A PROJECT ───────────────────────────────────────
//
// A coding chat (a hosted chat, hs_…) can be filed under a project as a link:
// the project's chat list then carries it under coding, shown only to those
// the chat itself lets view it, and its access, shares and sandbox stay its
// own. Filing asks what starting a project chat there asks, plus managing
// the chat.
//
//	factory.org_hosted_project  OrgHostedChatParams  -> {id, project}  GET  /v1/hosted/sessions/{id}/project
//	factory.org_hosted_file     OrgHostedFileParams  -> {id, project}  POST /v1/hosted/sessions/{id}/project
//
// An engine that serves them says "org_coding_chat_project" in hello.
//
// THE LINK IS THE ONE RECORD OF A HOSTED CHAT'S PROJECT. agents.create with
// org and workstream starts a chat already filed (hello agents.hosted.project),
// factory.org_move with kind session files one, and each agents.hosted_list
// row's hosted.workstream reads the same record, so every door agrees after
// any of them.

// FeatureOrgCodingChatProject is the hello word, exactly as the desk reads it.
// An organization's server that answers the routes lists the same word in GET
// /v1/features (api/org_features.go).
const FeatureOrgCodingChatProject = api.FeatureOrgCodingChatProject

// OrgHostedChatParams names a coding chat.
type OrgHostedChatParams struct {
	OrgConn
	ID string `json:"id"`
}

// OrgHostedFileParams files a coding chat in a project. Project is required:
// "" takes the chat out of its project, so a call that forgot the field never
// unfiles it.
type OrgHostedFileParams struct {
	OrgConn
	ID      string  `json:"id"`
	Project *string `json:"project"`
}

// orgHostedPattern is a coding chat id as the server makes it.
var orgHostedPattern = regexp.MustCompile(`^hs_[0-9a-f]{24}$`)

func orgHostedProjectPath(id string) (string, error) {
	id = strings.TrimSpace(id)
	if !orgHostedPattern.MatchString(id) {
		return "", Errorf(CodeBadParams, "id is not a hosted chat this organization gave")
	}
	return "/v1/hosted/sessions/" + id + "/project", nil
}

func init() {
	methods["factory.org_hosted_project"] = orgMethod[OrgHostedChatParams, json.RawMessage]("factory.org_hosted_project", func(p OrgHostedChatParams) (OrgRequest, error) {
		path, err := orgHostedProjectPath(p.ID)
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	})
	methods["factory.org_hosted_file"] = orgMethod[OrgHostedFileParams, json.RawMessage]("factory.org_hosted_file", func(p OrgHostedFileParams) (OrgRequest, error) {
		path, err := orgHostedProjectPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Project == nil {
			return OrgRequest{}, Errorf(CodeBadParams, `project is required ("" takes the chat out of its project)`)
		}
		project := strings.TrimSpace(*p.Project)
		if project != "" {
			if project, err = orgSegment("project", project); err != nil {
				return OrgRequest{}, err
			}
		}
		return OrgRequest{Method: http.MethodPost, Path: path, Body: map[string]string{"project": project}}, nil
	})
}
