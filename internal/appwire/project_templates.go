package appwire

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureProjectTemplates = "project_templates"

type projectTemplatesListParams struct {
	OrgConn
	Space string `json:"space"`
}

type projectTemplateParams struct {
	projectTemplatesListParams
	ID  string `json:"id"`
	Rev *int   `json:"rev"`
}

type projectTemplateSaveParams struct {
	projectTemplateParams
	Name     string                       `json:"name"`
	Headings []string                     `json:"headings"`
	Rules    *factory.WorkstreamRules     `json:"rules,omitempty"`
	Orders   []factory.WorkstreamOrderNew `json:"orders"`
}

type projectTemplateApplyParams struct {
	projectTemplateParams
	api.ProjectTemplateApply
}

func (p projectTemplateParams) request(method, suffix string, body any, initial bool) (OrgRequest, error) {
	path, err := orgWorkstreamPath(p.Space)
	if err != nil {
		return OrgRequest{}, err
	}
	if p.ID == "" || p.ID == "." || p.ID == ".." || strings.Contains(p.ID, "/") || p.Rev == nil {
		return OrgRequest{}, Errorf(CodeBadParams, "a template id and revision are required")
	}
	rev, err := orgRev(*p.Rev, initial)
	return OrgRequest{Method: method, Path: path + "/templates/" + url.PathEscape(p.ID) + suffix, IfMatch: rev, Body: body}, err
}

func init() {
	const list = "project.templates.list"
	methods[list] = orgMethod[projectTemplatesListParams, api.ProjectTemplates](list, func(p projectTemplatesListParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.Space)
		return OrgRequest{Method: http.MethodGet, Path: path + "/templates"}, err
	})
	const save = "project.templates.save"
	methods[save] = orgMethod[projectTemplateSaveParams, factory.ProjectTemplate](save, func(p projectTemplateSaveParams) (OrgRequest, error) {
		body := struct {
			Name     string                       `json:"name"`
			Headings []string                     `json:"headings"`
			Rules    *factory.WorkstreamRules     `json:"rules,omitempty"`
			Orders   []factory.WorkstreamOrderNew `json:"orders"`
		}{p.Name, p.Headings, p.Rules, p.Orders}
		return p.request(http.MethodPut, "", body, true)
	})
	const apply = "project.templates.apply"
	methods[apply] = orgMethod[projectTemplateApplyParams, api.ProjectTemplateResult](apply, func(p projectTemplateApplyParams) (OrgRequest, error) {
		return p.request(http.MethodPost, "/apply", p.ProjectTemplateApply, false)
	})
}
