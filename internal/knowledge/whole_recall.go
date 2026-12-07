package knowledge

import (
	"slices"
	"strings"
	"time"
)

// RecallPageMost bounds the pages one recall reads: the pages a person
// chooses, or those a whole-Library recall chooses for them.
const RecallPageMost = 8

// RecallCandidate is one page a whole-Library recall may read.
type RecallCandidate struct {
	ID, Title, Body string
	UpdatedAt       time.Time
}

// recallStopWords are question words that say nothing about a page.
var recallStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "what": true, "which": true, "who": true, "whom": true, "how": true,
	"why": true, "when": true, "where": true, "does": true, "did": true, "are": true, "was": true, "were": true,
	"with": true, "our": true, "you": true, "your": true, "this": true, "that": true, "from": true, "have": true,
	"has": true, "can": true, "should": true, "would": true, "will": true, "about": true, "there": true, "they": true,
}

// RankRecallPages orders the pages whose title or words meet the question's
// words, best first (a word in the title counts three, in the words one;
// ties go to the newer page). A page no word meets is left out.
func RankRecallPages(question string, pages []RecallCandidate) []RecallCandidate {
	terms := []string{}
	for _, term := range questionTerms(question) {
		if !recallStopWords[term] && len(terms) < 12 {
			terms = append(terms, term)
		}
	}
	type scored struct {
		page  RecallCandidate
		score int
	}
	var out []scored
	for _, page := range pages {
		title, body := foldText(page.Title), foldText(page.Body)
		score := 0
		for _, term := range terms {
			if strings.Contains(title, term) {
				score += 3
			}
			if strings.Contains(body, term) {
				score++
			}
		}
		if score > 0 {
			out = append(out, scored{page, score})
		}
	}
	slices.SortFunc(out, func(a, b scored) int {
		if a.score != b.score {
			return b.score - a.score
		}
		if c := b.page.UpdatedAt.Compare(a.page.UpdatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.page.ID, b.page.ID)
	})
	ranked := make([]RecallCandidate, len(out))
	for i, s := range out {
		ranked[i] = s.page
	}
	return ranked
}
