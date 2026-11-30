package appwire

import (
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// OrgConversationShareParams creates a fixed read-only copy of an owned chat
// or Afi conversation for one member.
type OrgConversationShareParams struct {
	OrgResourceParams
	Recipient string `json:"recipient"`
}

// OrgConversationShareID identifies a copy for reading or revoking it.
type OrgConversationShareID struct {
	OrgConn
	Share string `json:"share"`
}

func conversationSharePath(p OrgConversationShareID) (string, error) {
	id, err := orgSegment("share", p.Share)
	if err != nil {
		return "", err
	}
	return "/v1/conversation-shares/" + url.PathEscape(id), nil
}

func init() {
	methods["factory.org_conversation_share"] = orgMethod[OrgConversationShareParams, api.ConversationShare]("factory.org_conversation_share", func(p OrgConversationShareParams) (OrgRequest, error) {
		path, err := orgResourcePath(p.OrgResourceParams)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Kind != "chat" && p.Kind != "session" {
			return OrgRequest{}, Errorf(CodeBadParams, "the source must be a chat or Afi session")
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/conversation-shares", Body: api.ConversationShareNew{Recipient: p.Recipient}}, nil
	})
	methods["factory.org_conversation_share_read"] = orgMethod[OrgConversationShareID, api.ConversationShareView]("factory.org_conversation_share_read", func(p OrgConversationShareID) (OrgRequest, error) {
		path, err := conversationSharePath(p)
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	})
	methods["factory.org_conversation_share_revoke"] = orgMethod[OrgConversationShareID, Empty]("factory.org_conversation_share_revoke", func(p OrgConversationShareID) (OrgRequest, error) {
		path, err := conversationSharePath(p)
		return OrgRequest{Method: http.MethodDelete, Path: path}, err
	})
}
