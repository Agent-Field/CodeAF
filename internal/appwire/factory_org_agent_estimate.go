package appwire

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A PROJECT AGENT MESSAGE PRICED BEFORE SEND ──────────────────────────────
//
// factory.org_workstream_agent_send_estimate {connection, id, text, chat?,
// model} answers api.AgentMessageEstimate {usd, model, estimate, basis,
// approval, expires_at} without running a model. Sending the same text, chat
// and model with `approval` to factory.org_workstream_agent_send runs the turn
// held to the quoted usd. The server checks every rule an ordinary send
// meets; under Afi's spend permission "ask" the approved quote is the asking.

// OrgWorkstreamAgentEstimateParams is one message to price.
type OrgWorkstreamAgentEstimateParams struct {
	OrgConn
	ID    string `json:"id"`
	Text  string `json:"text"`
	Chat  string `json:"chat,omitempty"`
	Model string `json:"model"`
}

func withFactoryOrgAgentEstimateFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, api.FeatureAgentMessageEstimate)
	}
	return hello
}

// orgAgentPriced adds a priced send's model and approval to body.
func orgAgentPriced(body map[string]any, model, approval string, planning bool) error {
	if model == "" && approval == "" {
		return nil
	}
	if planning || !factory.ModelID(model) || strings.TrimSpace(approval) == "" {
		return Errorf(CodeBadParams, "a priced message sends its model and the estimate's approval, and is not a planning message")
	}
	body["model"], body["approval"] = model, approval
	return nil
}

func init() {
	const name = "factory.org_workstream_agent_send_estimate"
	methods[name] = orgMethod[OrgWorkstreamAgentEstimateParams, api.AgentMessageEstimate](name, func(p OrgWorkstreamAgentEstimateParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		text := strings.TrimSpace(p.Text)
		if text == "" || len(text) > orgAgentMessageMost {
			return OrgRequest{}, Errorf(CodeBadParams, "text is 1 to 16384 bytes of words")
		}
		if !factory.ModelID(p.Model) {
			return OrgRequest{}, Errorf(CodeBadParams, "model is a models.list id")
		}
		chat, err := orgChatID(p.Chat)
		if err != nil {
			return OrgRequest{}, err
		}
		body := map[string]any{"text": text, "model": p.Model}
		if chat != "" {
			body["chat"] = chat
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/agent/messages/estimate", Body: body}, nil
	})
}
