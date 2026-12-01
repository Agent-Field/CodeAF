package api

import "time"

type TurnEffect struct {
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	Rev       int       `json:"rev"`
	UndoUntil time.Time `json:"undo_until"`
	Actions   []string  `json:"actions"`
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
