package appwire

import (
	"net/http"
	"net/url"
	"strconv"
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

// FeatureOrgChatsAround names org.chats.around: the lines around one
// org.chats.search hit, read under the same rules the search reads under.
const FeatureOrgChatsAround = "org.chats_around"

type orgChatAroundParams struct {
	OrgConn
	Workstream string `json:"workstream"`
	Chat       string `json:"chat"`
	Seq        int    `json:"seq"`
	// Owner is the hit's owner, for a chat another person shared; absent is the caller's own.
	Owner string `json:"owner,omitempty"`
}

func init() {
	const name = "org.chats.around"
	methods[name] = orgMethod[orgChatAroundParams, api.OrgChatWindow](name, func(p orgChatAroundParams) (OrgRequest, error) {
		ws, err := orgSegment("workstream", p.Workstream)
		if err != nil {
			return OrgRequest{}, err
		}
		chat, err := orgChatID(p.Chat)
		if err != nil || chat == "" {
			return OrgRequest{}, Errorf(CodeBadParams, "chat is not a chat this organization gave")
		}
		if p.Seq < 1 {
			return OrgRequest{}, Errorf(CodeBadParams, "seq is the hit's message sequence")
		}
		q := url.Values{"chat": {chat}, "seq": {strconv.Itoa(p.Seq)}}
		if strings.TrimSpace(p.Owner) != "" {
			owner, err := orgHandle(p.Owner)
			if err != nil {
				return OrgRequest{}, err
			}
			q.Set("owner", owner)
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/searchref/workstreams/" + ws + "/messages/around?" + q.Encode()}, nil
	})
}
