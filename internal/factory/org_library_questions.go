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
}

type OrgLibraryQuestions struct {
	Questions []OrgLibraryQuestionView `json:"questions"`
	Truncated bool                     `json:"truncated,omitempty"`
}

const OrgLibraryQuestionMost = 4000
