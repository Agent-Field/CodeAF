package appwire

import (
	"net/http"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── ASKING AN ORGANIZATION'S AGENT FROM A PLACE OF ONE'S OWN ───────────────
//
// A canvas on the person's own computer reaches one of the organization's
// agents as that person (factory/serve org_agent_ask.go): the message goes
// into the person's chat with that agent in their space, under every rule
// and limit that space's chats have, and the answer arrives there.
//
//	org.agents.reachable  {connection}                                   -> {agents[]}            GET  /v1/agents/reachable
//	org.agents.ask        {connection, agent, text, place, tz?}          -> {workstream, chat, turn, agent} POST /v1/agents/{agent}/ask
//
// place is {kind: "canvas", id, name, frame?, node?}. An engine that serves
// them says "org.agents.ask" in hello.

// FeatureOrgAgentsAsk is the hello word for both methods.
const FeatureOrgAgentsAsk = api.FeatureOrgAgentsAsk

type orgAgentAskParams struct {
	OrgConn
	Agent string `json:"agent"`
	api.OrgAgentAsk
}

func init() {
	const reachable = "org.agents.reachable"
	methods[reachable] = filled(orgMethod[OrgConn, api.OrgAgentList](reachable, func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/agents/reachable"}, nil
	}), func(l *api.OrgAgentList) { l.Agents = nonNil(l.Agents) })
	methods[FeatureOrgAgentsAsk] = orgMethod[orgAgentAskParams, api.OrgAgentAsked](FeatureOrgAgentsAsk, func(p orgAgentAskParams) (OrgRequest, error) {
		path, err := orgAgentPath(p.Agent)
		if err != nil {
			return OrgRequest{}, err
		}
		text := strings.TrimSpace(p.Text)
		if text == "" || len(text) > orgAgentMessageMost {
			return OrgRequest{}, Errorf(CodeBadParams, "text is 1 to 16384 bytes of words")
		}
		place := p.Place
		if place.Kind != api.OrgAgentPlaceCanvas || strings.TrimSpace(place.ID) == "" || strings.TrimSpace(place.Name) == "" {
			return OrgRequest{}, Errorf(CodeBadParams, `place is {kind:"canvas", id, name, frame?, node?}`)
		}
		for _, s := range []string{place.ID, place.Name, place.Frame, place.Node} {
			if len(s) > api.OrgAgentPlaceMost {
				return OrgRequest{}, Errorf(CodeBadParams, "each of place's words is at most %d bytes", api.OrgAgentPlaceMost)
			}
		}
		body := api.OrgAgentAsk{Text: text, Place: place}
		if tz := strings.TrimSpace(p.TZ); tz != "" && len(tz) <= 64 {
			body.TZ = tz
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/ask", Body: body}, nil
	})
}
