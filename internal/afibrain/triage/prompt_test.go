package triage

import (
	"strings"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Money still on its way back to the person outlives the booking or order
// it came from and waits on whoever pays it, so the prompt keys it as its
// own case instead of folding it into the reference it names.
func TestThePromptKeysMoneyStillOwedApartFromItsBooking(t *testing.T) {
	s := systemPrompt(ab.Default)
	i := strings.Index(s, "- topic.key:")
	if i < 0 {
		t.Fatal("no topic.key rule")
	}
	rule := s[i:]
	rule = rule[:strings.Index(rule[1:], "\n- ")+1]
	for _, want := range []string{"refund", "its own case", "until the money arrives"} {
		if !strings.Contains(rule, want) {
			t.Errorf("the topic.key rule does not say %q:\n%s", want, rule)
		}
	}
}
