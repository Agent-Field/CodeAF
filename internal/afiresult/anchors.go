// Package afiresult ties what Afi did to the sentence or source item that caused it.
package afiresult

import (
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Anchor places the results of one sentence at its end in the cleaned text.
// At counts UTF-16 code units, the unit the desk indexes strings by.
type Anchor struct {
	At     int      `json:"at"`
	Causes []string `json:"causes"`
}

// AnchorsMost and CausesMost bound what one reply can carry.
const (
	AnchorsMost = 32
	CausesMost  = 32
)

var (
	markerRE = regexp.MustCompile(`(?i)[ \t]*\[\[\s*cause\s*:([^\[\]]*)\]\]`)
	causeRE  = regexp.MustCompile(`^(mail|calendar|slack|job|run):[A-Za-z0-9._\-/@#:+=]{1,200}$`)
)

// Cause returns id in canonical cause form when it is a valid cause id:
// <kind>:<id> with kind one of mail, calendar, slack, job or run.
func Cause(id string) (string, bool) {
	id = strings.TrimSpace(id)
	if i := strings.IndexByte(id, ':'); i > 0 {
		id = strings.ToLower(id[:i]) + id[i:]
	}
	if !causeRE.MatchString(id) {
		return "", false
	}
	return id, true
}

// ParseAnchors removes every [[cause: …]] marker from text. Each marker with
// at least one valid cause id becomes an anchor at the point the marker stood,
// after the sentence's end punctuation. Text without markers comes back as is.
func ParseAnchors(text string) (string, []Anchor) {
	spans := markerRE.FindAllStringSubmatchIndex(text, -1)
	if len(spans) == 0 {
		return text, nil
	}
	var b strings.Builder
	b.Grow(len(text))
	var anchors []Anchor
	at, last := 0, 0
	for _, s := range spans {
		at += units(text[last:s[0]])
		b.WriteString(text[last:s[0]])
		last = s[1]
		causes := splitCauses(text[s[2]:s[3]])
		if len(causes) == 0 {
			continue
		}
		if n := len(anchors); n > 0 && anchors[n-1].At == at {
			anchors[n-1].Causes = addCauses(anchors[n-1].Causes, causes...)
			continue
		}
		if len(anchors) < AnchorsMost {
			anchors = append(anchors, Anchor{At: at, Causes: causes})
		}
	}
	b.WriteString(text[last:])
	return b.String(), anchors
}

func splitCauses(list string) []string {
	var out []string
	for _, part := range strings.Split(list, ",") {
		if id, ok := Cause(part); ok {
			out = addCauses(out, id)
		}
	}
	return out
}

// addCauses appends ids not already present, up to CausesMost.
func addCauses(list []string, ids ...string) []string {
	for _, id := range ids {
		if len(list) >= CausesMost {
			break
		}
		dup := false
		for _, have := range list {
			if have == id {
				dup = true
				break
			}
		}
		if !dup {
			list = append(list, id)
		}
	}
	return list
}

func units(s string) int {
	n := 0
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		if l := utf16.RuneLen(r); l > 0 {
			n += l
		} else {
			n++
		}
	}
	return n
}
