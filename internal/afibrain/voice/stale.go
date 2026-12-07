package voice

import (
	"strings"
	"unicode"
	"unicode/utf8"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// StaleValues are the values a thread's fact history no longer holds (V8):
// every superseded value that no current value still says. A value that
// came back (A → B → A) is current again, and a value a current one
// contains ("confirmed" inside "confirmed; overlaps the offsite") is still
// true. Order follows the history, without repeats.
func StaleValues(history []ab.Fact) []string {
	var cur []string
	for _, f := range history {
		if f.Current() && strings.TrimSpace(f.Value) != "" {
			cur = append(cur, strings.ToLower(f.Value))
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, f := range history {
		v := strings.TrimSpace(f.Value)
		if f.Current() || v == "" || seen[v] || stillSaid(strings.ToLower(v), cur) {
			continue
		}
		seen[v] = true
		out = append(out, f.Value)
	}
	return out
}

// stillSaid reports whether a current value says v as whole words: "2:00
// pm" is not said by "12:00 pm".
func stillSaid(v string, cur []string) bool {
	for _, c := range cur {
		for off := 0; ; {
			i := strings.Index(c[off:], v)
			if i < 0 {
				break
			}
			start, end := off+i, off+i+len(v)
			off = start + 1
			before, _ := utf8.DecodeLastRuneInString(c[:start])
			after, _ := utf8.DecodeRuneInString(c[end:])
			if (start == 0 || !wordRune(before)) && (end == len(c) || !wordRune(after)) {
				return true
			}
		}
	}
	return false
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
