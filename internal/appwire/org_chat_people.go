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

// FeatureOrgChatMentions names org.chat_mention.
const FeatureOrgChatMentions = "org.chat_mentions"

type orgChatMentionParams struct {
	OrgConn
	Chat     string   `json:"chat"`
	Message  string   `json:"message"`
	Mentions []string `json:"mentions"`
}

func init() {
	const name = "org.chat_mention"
	methods[name] = orgMethod[orgChatMentionParams, api.ChatMentionResult](name, func(p orgChatMentionParams) (OrgRequest, error) {
		chat, err := orgSegment("chat", p.Chat)
		if err != nil {
			return OrgRequest{}, err
		}
		if len(p.Mentions) == 0 || len(p.Mentions) > 20 || !plainText(p.Message, 64) {
			return OrgRequest{}, Errorf(CodeBadParams, "send message (your id for it) and 1–20 mentions")
		}
		return OrgRequest{Method: http.MethodPost, Path: "/v1/resources/chat/" + chat + "/mentions",
			Body: map[string]any{"message": p.Message, "mentions": p.Mentions}}, nil
	})
}
