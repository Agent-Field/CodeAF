package appwire

// FeatureAgentsSetAppToolsOnly names an engine that keeps an agent made
// before agents.create took app_tools_only off this computer from now on
// (agents.set_app_tools_only).
const FeatureAgentsSetAppToolsOnly = "agents.set_app_tools_only"

// AppToolsOnlySetParams names the agent to keep off this computer.
type AppToolsOnlySetParams struct {
	AgentID string `json:"agent_id"`
}

// AppToolsOnlySet is the mark as the engine keeps it: always true, because
// the method only ever takes the computer away.
type AppToolsOnlySet struct {
	AgentID      string `json:"agent_id"`
	AppToolsOnly bool   `json:"app_tools_only"`
}

// AppToolsOnlySetter is an engine that marks an existing agent app-tools-only:
// the mark is kept as agents.create keeps it, and an open conversation is
// opened again with the app's tools alone. Marking a marked agent again is
// the same answer and changes nothing.
type AppToolsOnlySetter interface {
	SetAppToolsOnly(id string) (AppToolsOnlySet, error)
}

func withAppToolsOnlySetFeature(h Hello, e Engine) Hello {
	if _, ok := e.(AppToolsOnlySetter); ok {
		return withFeature(h, FeatureAgentsSetAppToolsOnly)
	}
	return h
}

func init() {
	methods["agents.set_app_tools_only"] = typed(func(e Engine, p AppToolsOnlySetParams) (*AppToolsOnlySet, error) {
		if p.AgentID == "" {
			return nil, Errorf(CodeBadParams, "agents.set_app_tools_only needs an agent_id")
		}
		// An organization's chat runs on its server and never had this
		// computer to be kept off, as agents.create says of the same word.
		if _, _, hosted := ParseHostedAgentID(p.AgentID); hosted {
			return nil, Errorf(CodeBadParams, "app_tools_only goes with a chat on this computer")
		}
		setter, ok := e.(AppToolsOnlySetter)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve agents.set_app_tools_only")
		}
		out, err := setter.SetAppToolsOnly(p.AgentID)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
