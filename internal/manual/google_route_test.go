package manual

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/googleroute"
)

// C9: The shipped Google help keeps the updated refusal messages, ZDR note,
// and recovery directions in one retrievable section without naming model families.
func TestGoogleRouteHelpQuotesTheRefusals(t *testing.T) {
	help := chatSection(t, "accounts", "Which models can use Gmail and Calendar data")
	for _, phrase := range []string{googleroute.ToolRefusal, googleroute.ChatRefusal, googleroute.AfiIdle, "Zero Data Retention", "save memories", "Afi pauses", "Switch back"} {
		if !strings.Contains(help, phrase) {
			t.Errorf("Google model help is missing %q", phrase)
		}
	}
	if size := utf8.RuneCountInString(help); size > 2000 {
		t.Errorf("Google model help is %d characters", size)
	}
	for _, section := range Chat().Sections() {
		if strings.Contains(flatten(section.Body), "openai/gpt-oss") {
			t.Errorf("manual section %s:%q still names obsolete model allowlist", section.Page, section.Title)
		}
	}
}
