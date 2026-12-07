package session

// Several separate questions in one ask. A model that needs three settings
// ("language, config format, license") asks them as three items under
// `questions`, each with its own suggested answers, rather than packing them
// into one free-text question a person has to answer in prose. The surface draws
// one row per item and sends every answer at once; the asker reads them back one
// line per item ([askQuestionLines]).

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// askQuestionsCap is how many separate questions one ask may carry. A card
// with more rows than this is a form, and a form is a different conversation.
const askQuestionsCap = 8

// AskItem is one of several separate questions an ask carries. Its JSON is the
// wire's spelling on both sides (the tool's arguments and the surface's ask),
// so the asker and the surface name the same fields.
type AskItem struct {
	ID       string          `json:"id"`
	Question string          `json:"question"`
	Options  []AskItemOption `json:"options,omitempty"`
	// AllowOther is nil where the asker said nothing, which allows words: a
	// question with suggested answers still takes an answer nobody suggested
	// unless the asker said it must not.
	AllowOther *bool `json:"allow_other,omitempty"`
	Optional   bool  `json:"optional,omitempty"`
}

// AskItemOption is one suggested answer to an [AskItem].
type AskItemOption struct {
	ID          string `json:"id,omitempty"`
	Label       string `json:"label"`
	Recommended bool   `json:"recommended,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

// AllowsOther reports whether the item takes words beside its options. An item
// with no options at all always does, because words are all it can take.
func (item AskItem) AllowsOther() bool {
	return len(item.Options) == 0 || item.AllowOther == nil || *item.AllowOther
}

// recommended is the item's recommended option, if the asker marked one.
func (item AskItem) recommended() (AskItemOption, bool) {
	for _, option := range item.Options {
		if option.Recommended {
			return option, true
		}
	}
	return AskItemOption{}, false
}

// normalizeAskItems trims what the asker wrote and gives every option an id:
// its place, counted from 1, where the asker gave none, so a surface can
// always answer by id.
func normalizeAskItems(items []AskItem) []AskItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]AskItem, len(items))
	for i, item := range items {
		item.ID = strings.TrimSpace(item.ID)
		item.Question = strings.TrimSpace(item.Question)
		options := make([]AskItemOption, len(item.Options))
		for j, option := range item.Options {
			option.ID = strings.TrimSpace(option.ID)
			option.Label = strings.TrimSpace(option.Label)
			option.Detail = strings.TrimSpace(option.Detail)
			if option.ID == "" {
				option.ID = strconv.Itoa(j + 1)
			}
			options[j] = option
		}
		item.Options = options
		out[i] = item
	}
	return out
}

// checkAskItems is [Question.Check]'s half for several questions: the refusal
// names what to fix, because the asker reads it and asks again.
func checkAskItems(items []AskItem) error {
	if len(items) > askQuestionsCap {
		return fmt.Errorf("at most %d questions in one ask", askQuestionsCap)
	}
	seen := map[string]bool{}
	for at, item := range items {
		if item.ID == "" || item.Question == "" {
			return fmt.Errorf("question %d needs an id and its question", at+1)
		}
		if seen[item.ID] {
			return fmt.Errorf("two questions share the id %q", item.ID)
		}
		seen[item.ID] = true
		ids, recommended := map[string]bool{}, 0
		for _, option := range item.Options {
			if option.Label == "" {
				return fmt.Errorf("question %q has an option with no label", item.ID)
			}
			if ids[option.ID] {
				return fmt.Errorf("question %q has two options with the id %q", item.ID, option.ID)
			}
			ids[option.ID] = true
			if option.Recommended {
				recommended++
			}
		}
		if recommended > 1 {
			return fmt.Errorf("question %q recommends more than one option", item.ID)
		}
	}
	return nil
}

// ResolveAnswers reads a surface's answers to several questions, keyed by
// question id with an option id or the person's own words, into the answers
// the asker reads: each option by its label, words as they were typed. A
// question left out is returned as left to the agent when it is optional and
// refused when it is not, and so is anything the question cannot take.
func (q Question) ResolveAnswers(given map[string]string) (map[string]string, []string, error) {
	if len(q.Questions) == 0 {
		return nil, nil, errors.New("this ask has no separate questions to answer")
	}
	known := map[string]bool{}
	for _, item := range q.Questions {
		known[item.ID] = true
	}
	for id := range given {
		if !known[id] {
			return nil, nil, fmt.Errorf("this ask has no question %q", id)
		}
	}
	answers := map[string]string{}
	var left []string
	for _, item := range q.Questions {
		value := strings.TrimSpace(given[item.ID])
		if value == "" {
			if !item.Optional {
				return nil, nil, fmt.Errorf("the question %q needs an answer", item.ID)
			}
			left = append(left, item.ID)
			continue
		}
		label, picked := "", false
		for _, option := range item.Options {
			if option.ID == value {
				label, picked = option.Label, true
				break
			}
		}
		if !picked {
			if !item.AllowsOther() {
				return nil, nil, fmt.Errorf("the question %q takes one of its options, not %q", item.ID, value)
			}
			label = value
		}
		answers[item.ID] = label
	}
	return answers, left, nil
}

// RecommendedAnswers is Let agent decide on several questions: each question's
// recommended answer by its label, and every question with none left to the
// agent.
func (q Question) RecommendedAnswers() (map[string]string, []string) {
	answers := map[string]string{}
	var left []string
	for _, item := range q.Questions {
		if option, ok := item.recommended(); ok {
			answers[item.ID] = option.Label
			continue
		}
		left = append(left, item.ID)
	}
	return answers, left
}

// askLeftWord opens the line naming the questions the person left to the
// asker. The manual quotes it.
const askLeftWord = "left to you: "

// askQuestionLines is the answer to several questions as the asker reads it:
// one `<question id>: <answer>` line per question, in the order it asked them,
// and one line naming those left to it.
func askQuestionLines(q Question, answer Answer) string {
	if len(q.Questions) == 0 || (len(answer.Answers) == 0 && len(answer.LeftToAgent) == 0) {
		return ""
	}
	lines := make([]string, 0, len(q.Questions)+1)
	for _, item := range q.Questions {
		if value, ok := answer.Answers[item.ID]; ok {
			lines = append(lines, item.ID+": "+value)
		}
	}
	if len(answer.LeftToAgent) > 0 {
		lines = append(lines, askLeftWord+strings.Join(answer.LeftToAgent, ", "))
	}
	return strings.Join(lines, "\n")
}
