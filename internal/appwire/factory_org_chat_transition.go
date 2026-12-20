package appwire

import (
	"encoding/json"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureOrgChatTransitions = "org_chat_transitions"

type orgChatTransition struct {
	OrgConn
	ID           string `json:"id"`
	Chat         string `json:"chat"`
	Name         string `json:"name"`
	Instructions string `json:"instructions,omitempty"`
	Helper       string `json:"helper,omitempty"`
}

func (p orgChatTransition) path(verb string) (string, error) {
	path, err := orgWorkstreamPath(p.ID)
	if err != nil {
		return "", err
	}
	chat, err := orgChatID(p.Chat)
	if err != nil {
		return "", err
	}
	if chat == "" {
		return "", Errorf(CodeBadParams, "a chat id is required")
	}
	return path + "/chats/" + chat + "/" + verb, nil
}

type orgChatAlwaysOff struct {
	OrgConn
	ID   string `json:"id"`
	Chat string `json:"chat"`
	Rev  int    `json:"rev"`
}

type orgChatDelete struct {
	OrgConn
	ID      string `json:"id"`
	Chat    string `json:"chat"`
	Confirm bool   `json:"confirm"`
}

func init() {
	const remove = "factory.org_workstream_chat_delete"
	methods[remove] = orgMethod[orgChatDelete, json.RawMessage](remove, func(p orgChatDelete) (OrgRequest, error) {
		if !p.Confirm {
			return OrgRequest{}, Errorf(CodeBadParams, "confirm is required")
		}
		path, err := (orgChatTransition{ID: p.ID, Chat: p.Chat}).path("delete")
		return OrgRequest{Method: http.MethodPost, Path: path, Body: map[string]bool{"confirm": true}}, err
	})
	const alwaysOff = "factory.org_workstream_chat_always_off"
	methods[alwaysOff] = orgMethod[orgChatAlwaysOff, api.AgentChatAlwaysOff](alwaysOff, func(p orgChatAlwaysOff) (OrgRequest, error) {
		path, err := (orgChatTransition{ID: p.ID, Chat: p.Chat}).path("always-off")
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgRev(p.Rev, false)
		return OrgRequest{Method: http.MethodPost, Path: path, IfMatch: rev}, err
	})
	const project = "factory.org_workstream_chat_project"
	methods[project] = orgMethod[orgChatTransition, json.RawMessage](project, func(p orgChatTransition) (OrgRequest, error) {
		path, err := p.path("project")
		return OrgRequest{Method: http.MethodPost, Path: path, Body: api.AgentChatProject{Name: p.Name}}, err
	})
	const alwaysOn = "factory.org_workstream_chat_always_on"
	methods[alwaysOn] = orgMethod[orgChatTransition, json.RawMessage](alwaysOn, func(p orgChatTransition) (OrgRequest, error) {
		path, err := p.path("always-on")
		return OrgRequest{Method: http.MethodPost, Path: path, Body: api.OrgAgentNew{Name: p.Name, Instructions: p.Instructions}}, err
	})
	const crew = "factory.org_workstream_chat_crew"
	methods[crew] = orgMethod[orgChatTransition, json.RawMessage](crew, func(p orgChatTransition) (OrgRequest, error) {
		path, err := p.path("crew")
		return OrgRequest{Method: http.MethodPost, Path: path, Body: api.AgentChatCrew{Name: p.Name, Instructions: p.Instructions, Helper: p.Helper}}, err
	})

}
