package api

import "github.com/Agent-Field/codeaf/internal/factory"

// StepConversationPage is one page of one kept round of a job's step
// conversation: GET /v1/jobs/{id}/steps/{step}/conversation. Rounds is every
// round of the step the factory kept, oldest first; Round is the one this
// page reads (the newest when none was asked). Entries start at Cursor, at
// most [StepConversationPageMost]; Next is the cursor of the following page,
// absent at the round's end. Cut is how many of the round's oldest lines were
// left out before it was kept ([factory.StepConversation.Cut]).
type StepConversationPage struct {
	Factory Factory             `json:"factory"`
	Job     int                 `json:"job"`
	Step    string              `json:"step"`
	Round   int                 `json:"round"`
	Rounds  []int               `json:"rounds"`
	Entries []factory.StepEntry `json:"entries"`
	Cut     int                 `json:"cut,omitempty"`
	Cursor  int                 `json:"cursor"`
	Next    int                 `json:"next,omitempty"`
}

// StepConversationPageMost is how many entries one page carries.
const StepConversationPageMost = 100
