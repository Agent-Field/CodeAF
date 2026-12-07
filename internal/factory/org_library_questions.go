package factory

import "time"

// OrgLibraryQuestion is a person's explicitly shared unanswered question.
type OrgLibraryQuestion struct {
	ID       string    `json:"id"`
	Question string    `json:"question"`
	By       string    `json:"by"`
	AskedAt  time.Time `json:"asked_at"`
}

type OrgLibraryQuestionNew struct {
	Question string `json:"question"`
}

type OrgLibraryQuestionView struct {
	OrgLibraryQuestion
	ByName string `json:"by_name,omitempty"`
	// Shared is how many words this question shares with a similar_to
	// search; absent on every other read. Hello feature
	// org.library.questions_similar.
	Shared int `json:"shared,omitempty"`
}

type OrgLibraryQuestions struct {
	Questions []OrgLibraryQuestionView `json:"questions"`
	Truncated bool                     `json:"truncated,omitempty"`
	// Total is how many questions match, Today how many of them were asked
	// today in the caller's timezone (UTC when none is given), and Earlier
	// how many come after this page. Next is the cursor that reads them
	// (?before=), absent on the last page. Only questions whose asker the
	// caller sees in People are listed or counted.
	Total   int    `json:"total"`
	Today   int    `json:"today"`
	Earlier int    `json:"earlier"`
	Next    string `json:"next,omitempty"`
}

const OrgLibraryQuestionMost = 4000
