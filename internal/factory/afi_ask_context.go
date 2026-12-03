package factory

import (
	"encoding/json"
	"strings"
	"time"
)

const AfiAskContextModel = "deepseek/deepseek-v4.1-flash"
const AfiAskContextMaxTokens = 700

type AfiAskContext struct {
	AskID string `json:"askId"`
	// Line is the summary in one sentence under fourteen words, for the
	// card's lip. A summary kept before it was written has none.
	Line        string          `json:"line,omitempty"`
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

// AfiAskLineWords is the most words [AfiAskContext.Line] keeps.
const AfiAskLineWords = 13

// DecodeAfiAskSummary reads the model's JSON summary into out. With labels,
// the outcomes must answer exactly those labels in order; with none (a card
// whose answers only its text names), they must answer something. A summary
// with no line takes its first sentence of why, cut to [AfiAskLineWords].
func DecodeAfiAskSummary(raw string, labels []string, out *AfiAskContext) bool {
	var summary struct {
		Line     string
		Happened []string
		Why      string
		Outcomes []AfiAskOutcome
	}
	if json.Unmarshal([]byte(raw), &summary) != nil || len(summary.Happened) < 2 || len(summary.Happened) > 4 ||
		strings.TrimSpace(summary.Why) == "" || len(summary.Outcomes) > 16 ||
		labels == nil && len(summary.Outcomes) == 0 || labels != nil && len(summary.Outcomes) != len(labels) {
		return false
	}
	short := func(text string) bool {
		n := len(strings.Fields(text))
		return n > 0 && n <= 20
	}
	for _, bullet := range summary.Happened {
		if !short(bullet) {
			return false
		}
	}
	for i, outcome := range summary.Outcomes {
		if labels != nil && outcome.Answer != labels[i] || labels == nil && strings.TrimSpace(outcome.Answer) == "" ||
			len(outcome.Effects) == 0 || len(outcome.Effects) > 4 {
			return false
		}
		for _, effect := range outcome.Effects {
			if !short(effect) {
				return false
			}
		}
	}
	out.Line, out.Happened, out.Why, out.Outcomes = AfiAskLine(summary.Line, summary.Why), summary.Happened, summary.Why, append([]AfiAskOutcome{}, summary.Outcomes...)
	return true
}

// AfiAskLine is the lip's sentence: line where the model wrote one, else why
// (a summary written or kept before line existed), cut to [AfiAskLineWords].
func AfiAskLine(line, why string) string {
	line = strings.TrimSpace(line)
	if line == "" {
		line = strings.TrimSpace(why)
	}
	if words := strings.Fields(line); len(words) > AfiAskLineWords {
		line = strings.TrimRight(strings.Join(words[:AfiAskLineWords], " "), ",;:") + "…"
	}
	return line
}
