package appwire

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const (
	FeatureOrgSkillsCatalog = "skills.org_catalog"
	FeatureOrgSkillsRead    = "skills.read"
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
		id, err := orgSegment("id", p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Revision < 1 {
			return OrgRequest{}, Errorf(CodeBadParams, "revision must name the skill revision you read")
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/skills/" + url.PathEscape(id) + "?revision=" + strconv.Itoa(p.Revision)}, nil
	})
}
