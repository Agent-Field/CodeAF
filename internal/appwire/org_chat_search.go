package appwire

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgChatsSearch names org.chats.search: words in the caller's own
// chats in one organization project, each hit anchored by chat and seq.
const FeatureOrgChatsSearch = "org.chats_search"

type orgChatSearchParams struct {
	OrgConn
	Workstream string `json:"workstream"`
	Query      string `json:"query"`
}

func init() {
	const name = "org.chats.search"
	methods[name] = orgMethod[orgChatSearchParams, api.OrgChatSearch](name, func(p orgChatSearchParams) (OrgRequest, error) {
		ws, err := orgSegment("workstream", p.Workstream)
		if err != nil {
			return OrgRequest{}, err
		}
		query := strings.TrimSpace(p.Query)
		if query == "" || len(query) > 200 {
			return OrgRequest{}, Errorf(CodeBadParams, "send query, at most 200 bytes")
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/searchref/workstreams/" + ws + "/messages?q=" + url.QueryEscape(query)}, nil
	})
}
