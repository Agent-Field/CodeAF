package appwire

import (
	"context"
	"encoding/json"
)

// FactoryChatHandoffParams queues one owned Factory job using a chat's visible
// conversation. Using the backlog preserves the Factory's usual start flow.
type FactoryChatHandoffParams struct {
	Agent string `json:"agent"`
	FactoryJobCreateParams
}

type FactoryChatHandoffWriter interface {
	FactoryChatHandoff(context.Context, string, FactoryJobCreateParams) (FactoryJobActed, error)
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
		agent, err := required("agent", p.Agent)
		if err != nil {
			return nil, err
		}
		if err := prepCreate(&p.FactoryJobCreateParams); err != nil {
			return nil, err
		}
		if p.Assignee == nil || *p.Assignee == "" || p.Start == "now" || p.OpenIssue || p.Pipeline != "" {
			return nil, Errorf(CodeBadParams, "handoff needs an assignee and creates a backlog job")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := h.FactoryChatHandoff(ctx, agent, p.FactoryJobCreateParams)
		return &out, err
	})
}
