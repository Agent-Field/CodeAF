package appwire

import (
	"context"
	"encoding/json"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FactoryChatHandoffParams queues one owned Factory job using a chat's visible
// conversation. Using the backlog preserves the Factory's usual start flow.
type FactoryChatHandoffParams struct {
	Agent   string `json:"agent"`
	QuoteID string `json:"quote_id,omitempty"`
	FactoryJobCreateParams
}

type FactoryChatHandoffWriter interface {
	FactoryChatHandoff(context.Context, string, FactoryJobCreateParams) (FactoryJobActed, error)
}

const chatHandoffQuoteMethod = "factory.chat_handoff_quote"

type factoryChatHandoffQuoter interface {
	FactoryChatHandoffQuote(context.Context, string, FactoryJobCreateParams) (api.ChatHandoffQuote, error)
}

func checkChatHandoff(p *FactoryChatHandoffParams, quote bool) error {
	agent, err := required("agent", p.Agent)
	if err != nil {
		return err
	}
	p.Agent = agent
	if err := prepCreate(&p.FactoryJobCreateParams); err != nil {
		return err
	}
	if p.Assignee == nil || *p.Assignee == "" || p.OpenIssue {
		return Errorf(CodeBadParams, "handoff needs an assignee and cannot open an issue")
	}
	if p.Start != "now" {
		if quote || p.QuoteID != "" || p.Pipeline != "" {
			return Errorf(CodeBadParams, "a backlog handoff cannot pick a pipeline or carry a Start now quote")
		}
		return nil
	}
	if p.ClientID == "" || quote == (p.QuoteID != "") || p.Group != "" || p.Milestone != "" || p.Budget != nil || p.SplitFrom != nil ||
		p.QuoteID != "" && !plainText(p.QuoteID, 256) {
		return Errorf(CodeBadParams, "Start now requires a client_id and one approved chat handoff quote")
	}
	p.HandoffQuote = p.QuoteID
	return nil
}

func init() {
	const method = "factory.chat_handoff"
	methods[method] = shaped[FactoryChatHandoffParams, FactoryJobActed](func(e Engine, raw json.RawMessage) (*FactoryJobActed, error) {
		h, ok := e.(FactoryChatHandoffWriter)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", method)
		}
		var p FactoryChatHandoffParams
		if err := decodeStrict(method, raw, &p); err != nil {
			return nil, err
		}
		if err := checkChatHandoff(&p, false); err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := h.FactoryChatHandoff(ctx, p.Agent, p.FactoryJobCreateParams)
		return &out, err
	})
	methods[chatHandoffQuoteMethod] = shaped[FactoryChatHandoffParams, api.ChatHandoffQuote](func(e Engine, raw json.RawMessage) (*api.ChatHandoffQuote, error) {
		h, ok := e.(factoryChatHandoffQuoter)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not quote chat handoffs")
		}
		var p FactoryChatHandoffParams
		if err := decodeStrict(chatHandoffQuoteMethod, raw, &p); err != nil {
			return nil, err
		}
		if err := checkChatHandoff(&p, true); err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := h.FactoryChatHandoffQuote(ctx, p.Agent, p.FactoryJobCreateParams)
		return &out, err
	})
}
