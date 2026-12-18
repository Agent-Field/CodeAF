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
	// Messages are every message a person sent to this step while it ran
	// ([factory.StepMessage]), oldest first, with whether its runner heard
	// it; absent when none was sent.
	Messages []factory.StepMessage `json:"messages,omitempty"`
}

// StepConversationPageMost is how many entries one page carries.
const StepConversationPageMost = 100

// StepMessageSend is POST /v1/jobs/{id}/step_message: words for the step
// running now ([factory.StepMessage]).
type StepMessageSend struct {
	Round int    `json:"round,omitempty"`
	Step  string `json:"step"`
	Text  string `json:"text"`
}

// StepMessageSent answers a step message the factory took: ID is the
// message, pending until the step's runner says whether it heard it.
type StepMessageSent struct {
	Factory Factory `json:"factory"`
	Job     int     `json:"job"`
	Step    string  `json:"step"`
	ID      string  `json:"id"`
}
