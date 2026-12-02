package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgChatPeople names org.chat_people.
const FeatureOrgChatPeople = "org.chat_people"

type orgChatPeopleParams struct {
	OrgConn
	Chat string `json:"chat"`
}

func init() {
	const name = "org.chat_people"
	methods[name] = orgMethod[orgChatPeopleParams, api.ResourcePeople](name, func(p orgChatPeopleParams) (OrgRequest, error) {
		chat, err := orgSegment("chat", p.Chat)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/resources/chat/" + chat + "/people"}, nil
	})
}
