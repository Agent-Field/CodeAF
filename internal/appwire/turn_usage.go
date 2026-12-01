package appwire

// FeatureTurnUsage advertises metered usage on live turn completion.
const FeatureTurnUsage = "turn.usage"

// TurnUsage is metered usage reported by the conversation's completed
// stretches of this turn. Zero figures are omitted.
type TurnUsage struct {
	Input   int     `json:"input_tokens,omitempty"`
	Output  int     `json:"output_tokens,omitempty"`
	CostUSD float64 `json:"cost_usd,omitempty"`
}

// FeatureTurnCaveat advertises a typed partial-result link on failed turns.
const FeatureTurnCaveat = "turn.caveat"

// TurnCaveat names the retained answer of an unsuccessful turn.
type TurnCaveat struct {
	Kind  string `json:"kind" enum:"partial_result"`
	Entry string `json:"entry"`
}

const TurnCaveatPartialResult = "partial_result"

func withTurnFactsFeatures(hello Hello, e Engine) Hello {
	if s, ok := e.(interface{ SaysTurnFacts() bool }); ok && s.SaysTurnFacts() {
		return withFeature(withFeature(hello, FeatureTurnUsage), FeatureTurnCaveat)
	}
	return hello
}
