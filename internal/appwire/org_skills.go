package appwire

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const (
	FeatureOrgSkillsCatalog  = "skills.org_catalog"
	FeatureOrgSkillsRead     = "skills.read"
	FeatureOrgSkillsUsage    = "skills.usage"
	FeatureOrgSkillsSetScope = "skills.scope_set"
	// FeatureOrgSkillsCatalogUses: catalog rows carry description and the
	// caller's own uses of the listed revision.
	FeatureOrgSkillsCatalogUses = "skills.org_catalog_uses"
)

type OrgSkillsCatalogParams struct {
	OrgConn
	Cursor string `json:"cursor,omitempty"`
}

type OrgSkillReadParams struct {
	OrgConn
	ID       string `json:"id"`
	Revision int    `json:"revision"`
}

type OrgSkillUsageParams struct {
	OrgSkillReadParams
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

type OrgSkillScopeParams struct {
	OrgConn
	ID       string   `json:"id"`
	Revision *int     `json:"revision"`
	NewChats *bool    `json:"new_chats"`
	Roles    []string `json:"roles"`
	Scripts  string   `json:"scripts"`
}

func orgSkillPath(rawID string) (string, error) {
	id, err := orgSegment("id", rawID)
	if err != nil {
		return "", err
	}
	return "/v1/skills/" + url.PathEscape(id), nil
}

func init() {
	methods[FeatureOrgSkillsCatalog] = orgMethod[OrgSkillsCatalogParams, api.OrgSkillCatalog](FeatureOrgSkillsCatalog, func(p OrgSkillsCatalogParams) (OrgRequest, error) {
		path := "/v1/skills"
		if p.Cursor != "" {
			cursor, err := orgSegment("cursor", p.Cursor)
			if err != nil {
				return OrgRequest{}, err
			}
			path += "?cursor=" + url.QueryEscape(cursor)
		}
		return OrgRequest{Method: http.MethodGet, Path: path}, nil
	})

	methods[FeatureOrgSkillsRead] = orgMethod[OrgSkillReadParams, api.OrgSkill](FeatureOrgSkillsRead, func(p OrgSkillReadParams) (OrgRequest, error) {
		path, err := orgSkillPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Revision < 1 {
			return OrgRequest{}, Errorf(CodeBadParams, "revision must name the skill revision you read")
		}
		return OrgRequest{Method: http.MethodGet, Path: path + "?revision=" + strconv.Itoa(p.Revision)}, nil
	})

	methods[FeatureOrgSkillsUsage] = orgMethod[OrgSkillUsageParams, api.OrgSkillUsage](FeatureOrgSkillsUsage, func(p OrgSkillUsageParams) (OrgRequest, error) {
		path, err := orgSkillPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Revision < 1 {
			return OrgRequest{}, Errorf(CodeBadParams, "revision must name the skill revision you read")
		}
		query := url.Values{"revision": {strconv.Itoa(p.Revision)}}
		for key, value := range map[string]string{"from": p.From, "to": p.To, "cursor": p.Cursor} {
			if value != "" {
				query.Set(key, value)
			}
		}
		return OrgRequest{Method: http.MethodGet, Path: path + "/usage?" + query.Encode()}, nil
	})

	methods[FeatureOrgSkillsSetScope] = orgMethod[OrgSkillScopeParams, factory.OrgSkillScope](FeatureOrgSkillsSetScope, func(p OrgSkillScopeParams) (OrgRequest, error) {
		path, err := orgSkillPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Revision == nil || *p.Revision < 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "revision must name the scope revision you read")
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/scope", IfMatch: strconv.Itoa(*p.Revision),
			Body: map[string]any{"new_chats": p.NewChats, "roles": p.Roles, "scripts": p.Scripts}}, nil
	})
}
