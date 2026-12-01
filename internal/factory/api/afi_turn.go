package api

import "time"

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
