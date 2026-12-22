package appwire

// FeatureAgentsOffComputer names an engine that keeps an agent off this
// computer while it keeps the person's accounts, the web and memory (owner,
// 2026-12-20: the desktop's home Afi). The one word covers all four halves:
// agents.create's and crews.root.start's off_computer, agents.set_off_computer
// for an agent made before, and the off_computer an agent row carries.
//
// It is wider than app_tools_only, whose belt is the app's own tools alone,
// and equally shut: no shell, no file or folder hand, nothing that runs a
// program here, no task started on this computer, and every agent it starts
// kept off too. An agent marked both ways is app-tools-only.
const FeatureAgentsOffComputer = "agents.off_computer"

// OffComputerSetParams names the agent to keep off this computer.
type OffComputerSetParams struct {
	AgentID string `json:"agent_id"`
}

// OffComputerSet is the mark as the engine keeps it: always true, because the
// method only ever takes the computer away.
type OffComputerSet struct {
	AgentID     string `json:"agent_id"`
	OffComputer bool   `json:"off_computer"`
}

// OffComputerSetter is an engine that keeps an agent off this computer with its
// accounts, the web and memory: agents.create and crews.root.start take
// off_computer, agents.set_off_computer marks an agent that exists (and opens a
// conversation it holds again with that belt), and agent rows say so. Marking a
// marked agent again is the same answer and changes nothing.
type OffComputerSetter interface {
	SetOffComputer(id string) (OffComputerSet, error)
}

func withOffComputerFeature(h Hello, e Engine) Hello {
	if _, ok := e.(OffComputerSetter); ok {
		return withFeature(h, FeatureAgentsOffComputer)
	}
	return h
}

func init() {
	methods["agents.set_off_computer"] = typed(func(e Engine, p OffComputerSetParams) (*OffComputerSet, error) {
		if p.AgentID == "" {
			return nil, Errorf(CodeBadParams, "agents.set_off_computer needs an agent_id")
		}
		// An organization's chat runs on its server and never had this
		// computer to be kept off, as agents.create says of the same word.
		if _, _, hosted := ParseHostedAgentID(p.AgentID); hosted {
			return nil, Errorf(CodeBadParams, "off_computer goes with a chat on this computer")
		}
		setter, ok := e.(OffComputerSetter)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve agents.set_off_computer")
		}
		out, err := setter.SetOffComputer(p.AgentID)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
