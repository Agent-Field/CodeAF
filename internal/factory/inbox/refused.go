package inbox

import (
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/redact"
)

// refusal is the record of an entry refused before it became a job: its id
// and title cut to what a job may carry and made one line, so a title refused
// for its length is still read, and why, redacted.
func refusal(e Entry, why error, at time.Time) store.SourceRefusal {
	return store.SourceRefusal{At: at, ID: oneLineCut(e.ExternalID, MaxExternalID), Title: oneLineCut(e.Title, MaxTitle), Why: redact.Secrets(why.Error())}
}

// oneLineCut is s on one line, without control characters, at most most
// characters.
func oneLineCut(s string, most int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > most {
		s = string(r[:most])
	}
	return s
}
