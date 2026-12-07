package afibrain

import (
	"strings"
	"unicode"
)

// StarterChannels is the vocabulary Afi picks channel names from before it
// invents a word. Names are one lowercase noun: no dates, ids or people.
var StarterChannels = []string{"travel", "money", "customers", "code", "hiring", "people", "home", "health", "news", "learning", "legal", "events"}

// KindArea is each built-in kind's default area, the first guess for placement.
var KindArea = map[Kind]string{
	KindTravel: "travel", KindMoneyOffer: "money", KindExpense: "money",
	KindMeetingPrep: "events", KindIncident: "code", KindOpportunity: "customers",
}

// ChannelName normalizes a proposed channel name to one lowercase word of
// letters, or "" when it can't be one (digits, spaces, ids and dates are
// refused, not trimmed into something else).
func ChannelName(s string) string {
	s = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "#")))
	if len(s) < 2 || len(s) > 24 {
		return ""
	}
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return ""
		}
	}
	return s
}

// IsStarter reports whether a name is in the starter vocabulary.
func IsStarter(name string) bool {
	for _, w := range StarterChannels {
		if w == name {
			return true
		}
	}
	return false
}

// UniqueChannelName makes name unique against taken by refusing duplicates:
// it returns "" when taken (Afi then reuses the existing channel instead of
// minting "travel2"). The person's rename always wins, so callers pass the
// person's names in taken too.
func UniqueChannelName(name string, taken []string) string {
	n := ChannelName(name)
	for _, t := range taken {
		if t == n {
			return ""
		}
	}
	return n
}
