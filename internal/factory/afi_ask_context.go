package factory

import "time"

const AfiAskContextModel = "deepseek/deepseek-v4.1-flash"
const AfiAskContextMaxTokens = 700

type AfiAskContext struct {
	AskID       string          `json:"askId"`
	Happened    []string        `json:"happened"`
	Why         string          `json:"why"`
	Outcomes    []AfiAskOutcome `json:"outcomes"`
	Sources     []AfiAskSource  `json:"sources"`
	Since       AfiAskSince     `json:"since"`
	SinceKnown  bool            `json:"sinceKnown"`
	Model       string          `json:"model"`
	CostUSD     float64         `json:"costUSD"`
	Cached      bool            `json:"cached"`
	GeneratedAt time.Time       `json:"generatedAt"`
}

type AfiAskSince struct {
	Messages int `json:"messages"`
	Files    int `json:"files"`
}

type AfiAskOutcome struct {
	Answer  string   `json:"answer"`
	Effects []string `json:"effects"`
}

type AfiAskSource struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Label string `json:"label"`
	At    string `json:"at,omitempty"`
}

type AfiAskThread struct {
	ThreadID string `json:"threadId"`
}
