package wire

// THE SHADOW WEEK'S SETUP (Status.Setup). While the brain runs in shadow
// mode, its status names each step the person has not taken yet, so the desk
// can ask for it in one press instead of the person editing a file:
//
//   - SetupModelPin: the afi role has no pin of its own. Recommended is the
//     model the role resolves to unpinned, when that model is priced and
//     reachable; otherwise Candidates are the priced, reachable models,
//     cheapest first, unless one model answers every rung (then neither). The answer is the Models board's own write
//     (settings.models.set pins.afi), with that write's checks.
//   - SetupGoogle: no Google account is connected, so the brain reads no
//     mail or calendar. The answer is the app's own Google connect.
const (
	SetupModelPin = "model_pin"
	SetupGoogle   = "google"
)

// SetupStep is one missing step.
type SetupStep struct {
	Kind        string        `json:"kind" enum:"model_pin,google"`
	Recommended *ModelChoice  `json:"recommended,omitempty"`
	Candidates  []ModelChoice `json:"candidates,omitempty"`
}

// ModelChoice is a model the afi role may be pinned to: its id and provider
// as the pin is written, its name as the catalog gives it, and its published
// price in USD per million tokens.
type ModelChoice struct {
	ID       string  `json:"id"`
	Provider string  `json:"provider,omitempty"`
	Name     string  `json:"name"`
	InPerM   float64 `json:"inPerM"`
	OutPerM  float64 `json:"outPerM"`
}
