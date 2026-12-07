package api

import "time"

// FeatureAfiTurnReceipts says a task, file or automation create takes the
// desk's Afi chat and turn beside Afi's words (factory.AfiTurnRef), and keeps
// that turn's receipt so afi.turn.effects and afi.turn.undo take it back.
const FeatureAfiTurnReceipts = "afi_turn_receipts"

type TurnEffect struct {
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	Rev       int       `json:"rev"`
	UndoUntil time.Time `json:"undo_until"`
	Actions   []string  `json:"actions"`
	// External creations use ID as the local undo key and ObjectID for the
	// identifier returned by Provider. Provider connection details stay private.
	Provider              string `json:"provider,omitempty"`
	ObjectID              string `json:"object_id,omitempty"`
	UndoUnavailableReason string `json:"undo_unavailable_reason,omitempty"`
	// Causes are the source items the creation acted on, as cause ids such
	// as mail:<message id>, and Action is the tool or action that made it.
	// Both are absent while the turn's receipts do not record them.
	Causes []string `json:"causes,omitempty"`
	Action string   `json:"action,omitempty"`
}

type TurnEffects struct {
	Effects []TurnEffect `json:"effects"`
}

type TurnUndoObject struct {
	ID  string `json:"id"`
	Rev *int   `json:"rev"`
}

type TurnUndo struct {
	Objects []TurnUndoObject `json:"objects"`
}

type TurnUndoOutcome struct {
	ID      string `json:"id"`
	Status  int    `json:"status"`
	Message string `json:"message,omitempty"`
}

type TurnUndoResult struct {
	Outcomes []TurnUndoOutcome `json:"outcomes"`
}
