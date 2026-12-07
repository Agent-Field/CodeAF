package factory

import (
	"fmt"
	"strconv"
	"strings"
)

// TryBlocked is the word for a try a mechanical interruption ended (the
// report's ExecutionBlocked): it neither met nor missed its rule.
const TryBlocked = "blocked"

// TryResult is how one finished try of a step ended, as a person reads it on
// the job page: a word and a short reason. THE WORD IS THE STEP'S OWN RULE
// ([Stage.Until]), met or unmet, as [Met]
// judges it; the reason is counted from the report's structured fields
// (findings, exit, tests, claims) and never read from the step's prose, so a
// step that writes "all good" with two open findings still reads "not clean ·
// 2 findings". A checkpoint is not a finished try and has neither.
func TryResult(s Stage, r StageResult) (word, reason string) {
	if r.Checkpoint {
		return "", ""
	}
	if r.ExecutionBlocked != "" {
		return TryBlocked, ""
	}
	until := strings.TrimSpace(s.Until)
	if until == "" {
		until = UntilDone
	}
	if Met(s, r) {
		return until, metReason(until, r)
	}
	word = "not " + until
	if until == UntilNoNewFailures {
		word = "verification incomplete"
	}
	if r.Tests != nil && r.Tests.Failed > 0 {
		return word, strconv.Itoa(r.Tests.Failed) + " failed"
	}
	return word, Shortfall(r)
}

// metReason is the count that shows a met rule, "" when the rule has none.
func metReason(until string, r StageResult) string {
	switch until {
	case UntilClean:
		return "no findings"
	case UntilGreen, UntilNoNewFailures:
		if r.Tests != nil && r.Tests.Passed > 0 {
			return strconv.Itoa(r.Tests.Passed) + " passed"
		}
	case UntilProven:
		return claimsShown(r.Claims)
	}
	return ""
}

// Shortfall is why a report did not meet its rule, in a few counted words:
// no result, the findings, a failed exit, or how many claims were shown.
func Shortfall(r StageResult) string {
	switch {
	case !r.Done && r.Exit != 0:
		// A COMMAND THAT FAILED REPORTED NOTHING AND SAID THE ONE USEFUL FACT.
		return "exit " + strconv.Itoa(r.Exit)
	case !r.Done && r.Findings == 0:
		return "no result"
	case r.Findings == 1:
		return "1 finding"
	case r.Findings > 1:
		return strconv.Itoa(r.Findings) + " findings"
	case r.Exit != 0:
		return "exit " + strconv.Itoa(r.Exit)
	case len(r.Claims) == 0:
		return "no claims"
	}
	return claimsShown(r.Claims)
}

// claimsShown counts the claims marked ok with evidence against all of them.
func claimsShown(claims []Claim) string {
	return fmt.Sprintf("%d of %d claims shown", ClaimsShownCount(claims), len(claims))
}

// ClaimShown says one claim was shown: marked ok, with evidence.
func ClaimShown(cl Claim) bool {
	return cl.OK && strings.TrimSpace(cl.Evidence) != ""
}

// ClaimsShownCount is how many of claims were shown ([ClaimShown]).
func ClaimsShownCount(claims []Claim) int {
	shown := 0
	for _, cl := range claims {
		if ClaimShown(cl) {
			shown++
		}
	}
	return shown
}

// UnshownClaims is the text of each claim not shown ([ClaimShown]), in the
// report's order; nil when every claim was shown.
func UnshownClaims(claims []Claim) []string {
	var out []string
	for _, cl := range claims {
		if !ClaimShown(cl) {
			out = append(out, strings.TrimSpace(cl.Text))
		}
	}
	return out
}

// Bounds on [NotShownWords]: how many claims it quotes, and how long each
// quote may be before it is cut.
const (
	notShownQuoted = 2
	notShownRunes  = 60
)

// NotShownWords names the claims a report did not show, for the question a
// person reads: `Not shown: “a”, “b” and 3 more`. A LONG LIST IS COUNTED,
// NEVER PRINTED WHOLE: the first [notShownQuoted] are quoted, each cut to
// [notShownRunes], and the rest counted; the whole list is on the job's
// needs_you. "" when every claim was shown.
func NotShownWords(claims []Claim) string {
	unshown := UnshownClaims(claims)
	if len(unshown) == 0 {
		return ""
	}
	quoted := make([]string, 0, notShownQuoted)
	for _, text := range unshown[:min(len(unshown), notShownQuoted)] {
		if r := []rune(text); len(r) > notShownRunes {
			text = strings.TrimSpace(string(r[:notShownRunes-1])) + "…"
		}
		quoted = append(quoted, "“"+text+"”")
	}
	words := "Not shown: " + strings.Join(quoted, ", ")
	if rest := len(unshown) - len(quoted); rest > 0 {
		words += " and " + strconv.Itoa(rest) + " more"
	}
	return words
}
