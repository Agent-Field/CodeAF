// Package stepwire is the wire shape of a tool step's meaning: what a client
// draws beside a step's label (session's stepmeaning.go reads it from each
// call). It imports nothing of the engine's, so any wire package can carry it.
package stepwire

// StepRef is one of the person's things a step touches, as a client draws it
// as a chip: its kind, its id and the name a person knows it by.
type StepRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

// The kinds of thing a step touches.
const (
	StepRefConnector  = "connector"
	StepRefProject    = "project"
	StepRefTask       = "task"
	StepRefFile       = "file"
	StepRefChat       = "chat"
	StepRefPerson     = "person"
	StepRefAutomation = "automation"
)

// EffectKind is what a step does for the person in the world: sends,
// creates, changes or deletes something. [EffectNone] is a declared "only
// looks" and never travels.
type EffectKind string

const (
	EffectNone   EffectKind = ""
	EffectSend   EffectKind = "send"
	EffectCreate EffectKind = "create"
	EffectChange EffectKind = "change"
	EffectDelete EffectKind = "delete"
)

// StepEffect is what a step does on the person's behalf. While the step runs
// it is what it will do; once it ended well it is what it did, with what it
// made and how to take it back. A step that did not end well did nothing and
// carries no effect.
type StepEffect struct {
	Kind EffectKind `json:"kind"`
	// Words is the effect in one plain line, in the tense of where the step
	// is: "Creating a task: Book the venue", "Created a task: Book the venue".
	Words  string   `json:"words"`
	Target *StepRef `json:"target,omitempty"`
	// Undo is the id of the object the step made, which afi.turn.undo takes
	// back as {id: undo, rev: undo_rev} for the turn the step ran in; absent
	// when no engine path can take it back.
	Undo    string `json:"undo,omitempty"`
	UndoRev int    `json:"undo_rev,omitempty"`
	// Approval says the person was asked before it ran.
	Approval bool `json:"approval,omitempty"`
}

// StepFailure is what a failed step means for the person, in a class a
// client can say plainly, and the fix when there is one.
type StepFailure struct {
	Reason string   `json:"reason"`
	Fix    *StepFix `json:"fix,omitempty"`
}

// The classes of failure.
const (
	FailureNotConnected = "not_connected"
	FailureNoAccess     = "no_access"
	FailureNotFound     = "not_found"
	FailureTimedOut     = "timed_out"
	FailureOther        = "other"
)

// StepFix is the one action that puts a failure right.
type StepFix struct {
	Action    string `json:"action"`
	Connector string `json:"connector,omitempty"`
	Label     string `json:"label,omitempty"`
}

// FixConnect connects the named connector (plugins.describe says how).
const FixConnect = "connect"

// StepMeaning is a step's meaning beside its label. Every part is omitted
// when the rules cannot read it.
type StepMeaning struct {
	Source  *StepRef     `json:"source,omitempty"`
	Found   string       `json:"found,omitempty"`
	Effect  *StepEffect  `json:"effect,omitempty"`
	Failure *StepFailure `json:"failure,omitempty"`
}
