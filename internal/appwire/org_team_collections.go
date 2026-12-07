package appwire

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const FeatureOrgTeamCollections = "org.teams.collections"

type OrgTeamCollectionRef struct {
	OrgTeamParams
	Collection string `json:"collection,omitempty"`
}

type OrgTeamCollectionWrite struct {
	ClientID string `json:"client_id,omitempty"`
	OrgTeamCollectionRef
	Revision *int     `json:"revision"`
	Name     string   `json:"name,omitempty"`
	Projects []string `json:"projects,omitempty"`
}

func orgTeamCollectionsPath(team, collection string) (string, error) {
	path, err := orgTeamStatePath(team)
	if err != nil {
		return "", err
	}
	path += "/collections"
	if collection == "" {
		return path, nil
	}
	id, err := orgSegment("collection", collection)
	if err != nil {
		return "", err
	}
	return path + "/" + url.PathEscape(id), nil
}

func orgTeamCollectionWrite(method string, p OrgTeamCollectionWrite) (OrgRequest, error) {
	if p.Revision == nil || *p.Revision < 0 || method == http.MethodPost && (p.Collection != "" || *p.Revision != 0) || method != http.MethodPost && p.Collection == "" {
		return OrgRequest{}, Errorf(CodeBadParams, "send a collection and the expected revision, or revision zero to create")
	}
	path, err := orgTeamCollectionsPath(p.Team, p.Collection)
	if err != nil {
		return OrgRequest{}, err
	}
	if p.ClientID != "" && (method != http.MethodPost || len(p.ClientID) > 128 || !noControl(p.ClientID)) {
		return OrgRequest{}, Errorf(CodeBadParams, "client_id is only for creating a collection")
	}
	request := OrgRequest{Method: method, Path: path, IfMatch: strconv.Itoa(*p.Revision), IdempotencyKey: p.ClientID}
	if method != http.MethodDelete {
		request.Body = map[string]any{"name": p.Name, "projects": p.Projects}
	}
	return request, nil
}

func init() {
	const prefix = FeatureOrgTeamCollections + "."
	methods[prefix+"list"] = orgMethod[OrgTeamParams, factory.OrgTeamCollections](prefix+"list", func(p OrgTeamParams) (OrgRequest, error) {
		path, err := orgTeamCollectionsPath(p.Team, "")
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	})
	methods[prefix+"read"] = orgMethod[OrgTeamCollectionRef, factory.OrgTeamCollection](prefix+"read", func(p OrgTeamCollectionRef) (OrgRequest, error) {
		if p.Collection == "" {
			return OrgRequest{}, Errorf(CodeBadParams, "collection is required")
		}
		path, err := orgTeamCollectionsPath(p.Team, p.Collection)
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	})
	methods[prefix+"create"] = orgMethod[OrgTeamCollectionWrite, factory.OrgTeamCollection](prefix+"create", func(p OrgTeamCollectionWrite) (OrgRequest, error) {
		return orgTeamCollectionWrite(http.MethodPost, p)
	})
	methods[prefix+"update"] = orgMethod[OrgTeamCollectionWrite, factory.OrgTeamCollection](prefix+"update", func(p OrgTeamCollectionWrite) (OrgRequest, error) {
		return orgTeamCollectionWrite(http.MethodPut, p)
	})
	methods[prefix+"delete"] = orgMethod[OrgTeamCollectionWrite, Empty](prefix+"delete", func(p OrgTeamCollectionWrite) (OrgRequest, error) {
		return orgTeamCollectionWrite(http.MethodDelete, p)
	})
}
