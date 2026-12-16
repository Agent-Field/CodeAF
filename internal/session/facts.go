package session

import "time"

// facts.go is the SMALL SET OF FACTS A FRAME READS, gathered in one place.
//
// A surface sitting in front of a local agent asks these one at a time and each
// answer costs a lock: the model, the name the conversation gave itself, what
// has been spent, what the conversation weighs, how hard each model is being
// asked to think. That is the right shape at home, where a lock is nanoseconds.
//
// It is the WRONG shape over a connection. `codeaf chat --host devbox` puts an
// ssh pipe between the frame and every one of those questions, and a status
// line that asks five of them is five round trips per repaint — which is the
// defect this file exists to end. A [Facts] is the whole set as ONE value, so
// the engine can hand it over unasked and the surface can read it from memory
// (internal/remote's replica).
//
// NOTHING HERE IS DERIVED AND NOTHING HERE IS CACHED. Every field is copied
// straight off the agent at the moment it is read, which is what makes a Facts
// a photograph rather than a second authority — the engine machine stays the
// authority on every one of these (docs/REMOTE.md, Decision 6) and this is only
// how the picture travels.

// Facts is what a conversation says about itself in one value.
//
// EVERY FIELD IS A FACT A FRAME DRAWS, and nothing else is here: the transcript
// is not (it is large, and it is asked for once), the workspace is not (the
// welcome carries it and it never changes), the automations are not (they
// live on their own beat). The rule for adding a field is the one that put
// these five here — a frame or a keystroke reads it, so waiting on the wire for
// it is a terminal that has stopped repainting.
type Facts struct {
	ModelIdentity *ModelIdentity `json:"modelIdentity,omitempty"`
	// Memory is whether this request profile can use its saved notes. A missing
	// field identifies an older engine that only states it in the welcome;
	// an explicit false must travel when a full profile becomes lean.
	Memory *bool `json:"memory,omitempty"`
	// NeedsPerson names an outstanding human decision, including hidden chats.
	NeedsPerson bool `json:"needsPerson,omitempty"`
	// Model is the model the next request will use ([Agent.Model]).
	Model string `json:"model,omitempty"`
	// Title is the name the session gave itself ([Agent.Title]), and empty for
	// a conversation that has not earned one yet.
	Title      string `json:"title,omitempty"`
	ShortTitle string `json:"shortTitle,omitempty"` // Deprecated: accepted for old records; never used as a name.
	// Spent is the session's running total ([Agent.Usage]).
	Spent Usage `json:"spent,omitzero"`
	// ContextTokens is what the conversation weighs right now
	// ([Agent.ContextTokens]).
	ContextTokens int `json:"contextTokens,omitempty"`
	// ContextWindow and CompactAt are the window the conversation runs in and
	// the weight at which it compacts on its own, and Summarizing says a
	// summary request is in flight ([Agent.ContextUse], read with
	// ContextTokens under one lock). Absent means unknown — never zero room.
	ContextWindow int  `json:"contextWindow,omitempty"`
	CompactAt     int  `json:"compactAt,omitempty"`
	Summarizing   bool `json:"summarizing,omitempty"`
	// Reasoning is the level held for each model id anybody has dialled, keyed
	// the way [ReasoningKey] folds an id.
	//
	// IT IS THE WHOLE MAP AND NOT THE ONE LEVEL IN USE, because the question a
	// surface asks is per-model and not per-session: a picker draws a row for a
	// model nobody has switched to and names the level waiting on it, and ctrl+t
	// on that row reads the level back before cycling it. A photograph holding
	// only the current model's level would leave both of those asking over the
	// wire — which is the whole thing this type is here to stop.
	//
	// A model with no level set has NO ENTRY, never an empty one: the agent
	// stores absence as absence, and so does this.
	Reasoning map[string]string `json:"reasoning,omitempty"`
	// Thinking is the RESOLVED rung this conversation's next turn will ask for
	// ([Agent.ResolvedEffort]) — whichever scope decided it, and "" for a
	// conversation asking for no thinking at all, which the emptiness law draws
	// as nothing.
	//
	// IT IS THE RESOLVED RUNG AND NOT THE STORED ONE, because that is the word
	// the dial on the seam draws (internal/tui3's effortchip.go states the law:
	// what the cell says is what will happen). The stored rung is a question
	// asked once, by a person opening the dial, and it goes over the wire as its
	// own call rather than riding a photograph every frame reads.
	//
	// It is spelled `thinking` because that is the word every person-facing
	// surface already uses for this setting — the settings row, the task clause,
	// the dial itself — and a fact named one thing in the protocol and another on
	// the screen is two vocabularies for one ladder.
	Thinking string `json:"thinking,omitempty"`
	// Approval is the RESOLVED posture this conversation's tool gate is
	// standing at ([Agent.ResolvedApprovalPosture]) — ask, guardian, allow or
	// deny, whichever scope decided it, and "" for a session with no gate. It
	// rides the photograph for Thinking's reason: the approvals chip beside the
	// rung is drawn on every frame (internal/tui3's approvalchip.go).
	Approval string `json:"approval,omitempty"`
	// ApprovalSource is which layer decided [Approval]: flag, conversation,
	// project, profile or default. ApprovalFile is the project config file path
	// when ApprovalSource is project.
	ApprovalSource string `json:"approval_source,omitempty"`
	ApprovalFile   string `json:"approval_file,omitempty"`
	// Places is the folders this conversation is about, newest first
	// ([Agent.Places]) — the person's own attachments among them, told apart by
	// [PlaceRef.Arrival].
	//
	// IT RIDES THE PHOTOGRAPH BECAUSE THE FOLDER INDICATOR IS DRAWN ON A FRAME.
	// The surface shows what is attached beside the composer and offers a key to
	// remove one, so the set is asked for at repaint rate — and a reading that
	// went to the engine would make the repaint rate of a terminal a function of
	// a round trip, which is the exact defect internal/remote's replica.go
	// exists to end. It moves once per deliberate act and is a handful of short
	// strings, so it is the cheapest thing on this struct to state unasked.
	//
	// Nil is a conversation about nowhere else, which is nearly all of them.
	Places []PlaceRef `json:"places,omitempty"`
	// Skills is the names a person has put in front of this conversation by
	// hand, in attachment order ([Agent.AttachedSkills]).
	//
	// IT RIDES THE PHOTOGRAPH FOR THE FOLDERS' REASON: the skill chip above the
	// box is drawn on a frame, and the picker marks its rows from the same set
	// after every toggle. It moves once per deliberate act and is a few short
	// names. Nil is nothing attached, which is nearly every conversation.
	Skills []string `json:"skills,omitempty"`
	// Unsealed is whether the last seal of this conversation's calls failed
	// ([Agent.SealFailing]).
	//
	// IT RIDES THE PHOTOGRAPH BECAUSE THE `not sealed` SEGMENT IS DRAWN ON A
	// FRAME, and because the seal watch lives with the seat in the engine's
	// process, which is not the screen's on the ordinary launch. It is a flag
	// that is present only while true: a conversation that is sealing well, one
	// that is not sealed at all and an engine that predates the field all state
	// nothing, and the emptiness law draws nothing for each.
	Unsealed bool `json:"unsealed,omitempty"`
	// Renewal carries optional writer health; older engines leave it absent.
	Renewal *RenewalFact `json:"renewal,omitempty"`
}

// RenewalFact is a local renewal reading carried whole to a watching surface.
type RenewalFact struct {
	Since  time.Time     `json:"since,omitzero"`
	Period time.Duration `json:"period,omitempty"`
	Held   bool          `json:"held,omitempty"`
}

// LevelFor is the reasoning level held for one model id, and "" for a model
// nobody has dialled. It folds the id exactly as the agent's own map does, so a
// level set from a picker row is found again by a `/model <slug>` typed in
// another case.
func (f Facts) LevelFor(model string) string {
	if len(f.Reasoning) == 0 {
		return ""
	}
	return f.Reasoning[ReasoningKey(model)]
}

// ReasoningKey folds a model id the way the level map is keyed. It is exported
// because a REPLICA of that map lives on another machine (internal/remote) and
// two spellings of one folding rule is a level that is set under one key and
// looked up under another.
func ReasoningKey(model string) string { return reasoningKey(model) }

// FactSource is anything that can answer the five questions a [Facts] is made
// of. [Agent] satisfies it, and so does the slice of an agent an engine serves
// across a connection (internal/remote's WrappedAgent) — which is the point:
// ONE BUILDER fills a Facts, on either side of the seam, so the value a surface
// reads and the value a test builds cannot drift apart.
type FactSource interface {
	Model() string
	Title() string
	Usage() Usage
	ContextTokens() int
	ReasoningLevels() map[string]string
}

// FactsOf reads the whole set off one source.
//
// THE FIVE READS ARE NOT ATOMIC WITH EACH OTHER, and they do not need to be:
// each field is taken under the agent's own lock, so every one of them is a
// value that was true, and the set is published again the next time any of them
// moves. A frame drawn from a photograph in which the usage is one instant
// newer than the title is a frame nobody can tell from a correct one; a lock
// held across all five would be the conversation waiting on a status line.
func FactsOf(source FactSource) Facts {
	if source == nil {
		return Facts{}
	}
	facts := Facts{
		Model:         source.Model(),
		Title:         source.Title(),
		Spent:         source.Usage(),
		ContextTokens: source.ContextTokens(),
		Reasoning:     source.ReasoningLevels(),
	}
	if door, ok := source.(interface{ ModelIdentity() ModelIdentity }); ok {
		identity := door.ModelIdentity()
		facts.ModelIdentity = &identity
	}
	if door, ok := source.(interface{ ContextUse() ContextUse }); ok {
		use := door.ContextUse()
		facts.ContextTokens, facts.ContextWindow, facts.CompactAt, facts.Summarizing = use.Tokens, use.Window, use.Threshold, use.Summarizing
	}
	if door, ok := source.(interface{ Remembers() bool }); ok {
		memory := door.Remembers()
		facts.Memory = &memory
	}
	// AND THE FOLDERS, ASSERTED RATHER THAN REQUIRED. A capability that cannot
	// work is absent rather than broken, and a source that does not keep places —
	// a scripted test agent, a shape of engine that predates them — is not a
	// conversation about nowhere: it is one nobody can ask. Adding the method to
	// [FactSource] would make every one of those a compile error for a reading
	// they have no answer to.
	if door, ok := source.(PlaceSource); ok {
		facts.Places = door.Places()
	}
	if door, ok := source.(interface{ NeedsPerson() bool }); ok {
		facts.NeedsPerson = door.NeedsPerson()
	}
	// AND THE THINKING RUNG, ASSERTED FOR THE FOLDERS' REASON. A source with no
	// dial on it is not a conversation thinking at nothing: it is one nobody can
	// ask, and the surface at the other end of a wire must be able to tell those
	// two apart — which is what [remote.Welcome]'s own flag is for. A CAPABILITY
	// THAT CANNOT WORK IS ABSENT, NOT BROKEN, so the field stays empty here and
	// the dial is simply not drawn.
	if door, ok := source.(interface{ ResolvedEffort() string }); ok {
		facts.Thinking = door.ResolvedEffort()
	}
	// AND THE GATE'S POSTURE, on the same terms.
	if door, ok := source.(interface{ ResolvedApproval() ApprovalResolution }); ok {
		res := door.ResolvedApproval()
		facts.Approval = res.Posture
		facts.ApprovalSource = res.Source
		facts.ApprovalFile = res.File
	} else if door, ok := source.(interface{ ResolvedApprovalPosture() string }); ok {
		facts.Approval = door.ResolvedApprovalPosture()
	}
	// AND THE SKILLS PUT IN FRONT BY HAND, on the same terms. Absence is
	// stored as absence: an empty attachment is nil, not an empty list.
	if door, ok := source.(interface{ AttachedSkills() []string }); ok {
		if held := door.AttachedSkills(); len(held) > 0 {
			facts.Skills = held
		}
	}
	// AND WHETHER THE LAST SEAL FAILED, on the same terms.
	if door, ok := source.(interface{ SealFailing() bool }); ok {
		facts.Unsealed = door.SealFailing()
	}
	if door, ok := source.(interface {
		RenewalStatus() (time.Time, time.Duration, bool)
	}); ok {
		since, period, held := door.RenewalStatus()
		if period > 0 {
			facts.Renewal = &RenewalFact{Since: since, Period: period, Held: held}
		}
	}
	return facts
}

// PlaceSource is the slice of an agent that knows which folders a conversation
// is about. [Agent] satisfies it, and so does the slice an engine serves across
// a connection — which is the point: one photograph carries the set, so a
// surface drawing the folder indicator never asks over a wire.
type PlaceSource interface {
	Places() []PlaceRef
}

// Facts is this conversation's own photograph of itself.
func (a *Agent) Facts() Facts { return FactsOf(a) }

// ReasoningLevels is every model id somebody has dialled and the level it holds,
// as a plain map a wire can carry.
//
// IT HANDS BACK A COPY. The agent's own map is written under its lock by every
// picker keystroke, and a caller ranging over the live one while somebody
// presses ctrl+t is a race — so the copy is the contract, not an optimization.
// Nothing is here for a model set back to off: absence is stored as absence.
func (a *Agent) ReasoningLevels() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.reasoning) == 0 {
		return nil
	}
	levels := make(map[string]string, len(a.reasoning))
	for model, rung := range a.reasoning {
		levels[model] = rung.String()
	}
	return levels
}
