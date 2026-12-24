package connect

// CapabilityState describes the approval setting for a capability.
// Built-in accounts accept yes, ask and off. Custom MCP servers can also
// leave the conversation's approval decision unchanged.
type CapabilityState string

const (
	// StateInherit preserves the approval decision for a custom MCP server.
	StateInherit CapabilityState = "inherit"
	// StateYes is the person's named allow: this may run without asking.
	StateYes CapabilityState = "yes"
	// StateAsk puts the question before every call.
	StateAsk CapabilityState = "ask"
	// StateOff takes the capability away entirely — no tool, no listing, no
	// question. See the package comment on capability.go.
	StateOff CapabilityState = "off"
)

// valid reports whether a state is a built-in account choice. Anything else — a word
// from a hand-edited file, a value from a caller that built one by hand — is
// nonsense, and nonsense is never obeyed: it is refused on the way in and
// ignored on the way out.
func (s CapabilityState) valid() bool {
	switch s {
	case StateYes, StateAsk, StateOff:
		return true
	default:
		return false
	}
}

// defaultState is what a capability nobody has touched is worth.
//
// THE DEFAULTS ARE TODAY'S BEHAVIOUR, EXACTLY. A capability that only looks is
// already armed and already runs without a question, so its default is yes; a
// capability that acts in the person's name is already asked about by
// internal/approval's floor, so its default is ask. Nothing is off by default,
// because nothing is missing from the belt today.
//
// The consequence is the one that matters for the wiring wave: WIRING THIS IN
// CHANGES NOTHING until a person touches a control. Every state read before
// anybody has said anything reproduces the session they already had, so the
// panel can ship ahead of anybody's opinion about it.
func defaultState(c Capability) CapabilityState {
	if c.Acts {
		return StateAsk
	}
	return StateYes
}
