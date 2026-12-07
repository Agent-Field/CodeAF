package manual

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/googleroute"
)

// C7: The shipped Google help keeps both refusal messages and the recovery directions in one retrievable section.
func TestGoogleRouteHelpQuotesTheRefusals(t *testing.T) {
	help := chatSection(t, "accounts", "Why Gmail or Calendar will not work with DeepSeek or another model")
	for _, phrase := range []string{googleroute.ToolRefusal, googleroute.ChatRefusal, "save memories", "Afi pauses", "Switch back"} {
		if !strings.Contains(help, phrase) {
			t.Errorf("Google model help is missing %q", phrase)
		}
	}
	if size := utf8.RuneCountInString(help); size > 2000 {
		t.Errorf("Google model help is %d characters", size)
	}
}
