package appwire

import (
	"net/http"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const FeatureOrgMessages = "org.messages.start"

type orgDirectParams struct {
	OrgConn
	Recipient string `json:"recipient"`
}

func (p orgDirectParams) path() (string, error) {
	peer, err := orgHandle(p.Recipient)
	if err != nil {
		return "", err
	}
	return "/v1/messages/direct/" + peer, nil
}

type orgDirectSendParams struct {
	orgDirectParams
	factory.OrgMessageSend
	Revision *int `json:"revision"`
}

type orgDirectReadParams struct {
	orgDirectParams
	Cursor int `json:"cursor,omitempty"`
}

func orgMessageRevision(rev *int) (string, error) {
	if rev == nil || *rev < 0 {
		return "", Errorf(CodeBadParams, "a nonnegative revision is required")
	}
	return strconv.Itoa(*rev), nil
}

func init() {
	for _, name := range []string{FeatureOrgMessages, "org.messages.send"} {
		methods[name] = orgMethod[orgDirectSendParams, factory.OrgMessageSent](name, func(p orgDirectSendParams) (OrgRequest, error) {
			path, err := p.path()
			if err != nil {
				return OrgRequest{}, err
			}
			rev, err := orgMessageRevision(p.Revision)
			return OrgRequest{Method: http.MethodPost, Path: path, IfMatch: rev, Body: p.OrgMessageSend}, err
		})
	}
	const read = "org.messages.read"
	methods[read] = orgMethod[orgDirectReadParams, factory.OrgDirectThread](read, func(p orgDirectReadParams) (OrgRequest, error) {
		path, err := p.path()
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Cursor < 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "cursor cannot be negative")
		}
		return OrgRequest{Method: http.MethodGet, Path: path + "?cursor=" + strconv.Itoa(p.Cursor)}, nil
	})

	const mentions = "org.messages.mentions"
	methods[mentions] = orgMethod[orgMentionParams, factory.OrgMentionInbox](mentions, func(p orgMentionParams) (OrgRequest, error) {
		if p.Cursor < 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "cursor cannot be negative")
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/messages/mentions?cursor=" + strconv.Itoa(p.Cursor)}, nil
	})
}

type orgMentionParams struct {
	OrgConn
	Cursor int `json:"cursor,omitempty"`
}
