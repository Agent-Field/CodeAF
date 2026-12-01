package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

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

// OrgLocalConversationShareParams names an engine-owned local conversation to
// snapshot. The caller supplies a recipient and never supplies the messages.
type OrgLocalConversationShareParams struct {
	OrgConn
	Agent     string `json:"agent"`
	Recipient string `json:"recipient"`
}

type OrgLocalConversationSharer interface {
	OrgLocalConversationShare(context.Context, string, string, string) (api.ConversationShare, error)
}

func init() {
	const method = "factory.org_local_conversation_share"
	methods[method] = shaped[OrgLocalConversationShareParams, api.ConversationShare](func(e Engine, raw json.RawMessage) (*api.ConversationShare, error) {
		s, ok := e.(OrgLocalConversationSharer)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", method)
		}
		var p OrgLocalConversationShareParams
		if err := decodeStrict(method, raw, &p); err != nil {
			return nil, err
		}
		connection, err := p.id()
		if err != nil {
			return nil, err
		}
		agent, err := required("agent", p.Agent)
		if err != nil {
			return nil, err
		}
		recipient, err := orgHandle(p.Recipient)
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := s.OrgLocalConversationShare(ctx, connection, agent, recipient)
		return &out, err
	})
}

type conversationShareListParams struct {
	OrgConn
	Limit  int    `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

func init() {
	const name = "factory.org_conversation_share_list"
	methods[name] = orgMethod[conversationShareListParams, api.ConversationShareList](name, func(p conversationShareListParams) (OrgRequest, error) {
		values := url.Values{}
		if p.Limit != 0 {
			if p.Limit < 1 || p.Limit > api.ConversationShareListMax {
				return OrgRequest{}, Errorf(CodeBadParams, "conversation share list limit must be from 1 to 100")
			}
			values.Set("limit", strconv.Itoa(p.Limit))
		}
		if p.Cursor != "" {
			values.Set("cursor", p.Cursor)
		}
		path := "/v1/conversation-shares"
		if len(values) > 0 {
			path += "?" + values.Encode()
		}
		return OrgRequest{Method: http.MethodGet, Path: path}, nil
	})
}
