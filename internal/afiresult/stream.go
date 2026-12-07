package afiresult

import (
	"regexp"
	"strings"
)

// markerHeldMost bounds how much text an unfinished marker holds back.
const markerHeldMost = 8 << 10

var markerAtRE = regexp.MustCompile(`(?i)^\[\[\s*cause\s*:[^\[\]]*\]\]`)

// Stream removes cause markers from text that arrives in pieces. Write
// answers the part of the text that can be shown now; a piece that could
// still be the start of a marker is held until it completes or cannot be one.
type Stream struct {
	held string
}

// Write adds a piece of text and answers what can be shown.
func (s *Stream) Write(piece string) string {
	text := s.held + piece
	s.held = ""
	var out strings.Builder
	for {
		i := strings.Index(text, "[")
		if i < 0 {
			out.WriteString(text)
			return out.String()
		}
		out.WriteString(text[:i])
		text = text[i:]
		switch markerState(text) {
		case markerDone:
			text = text[len(markerAtRE.FindString(text)):]
		case markerOpen:
			s.held = text
			return out.String()
		default:
			out.WriteByte('[')
			text = text[1:]
		}
	}
}

// Flush answers whatever is still held, at the end of the text.
func (s *Stream) Flush() string {
	held := s.held
	s.held = ""
	return held
}

const (
	markerNot = iota
	markerOpen
	markerDone
)

// markerState says whether text, which starts with "[", starts with a whole
// marker, could still become one, or cannot.
func markerState(text string) int {
	if markerAtRE.MatchString(text) {
		return markerDone
	}
	if len(text) > markerHeldMost {
		return markerNot
	}
	if text == "[" {
		return markerOpen
	}
	if !strings.HasPrefix(text, "[[") {
		return markerNot
	}
	rest := strings.TrimLeft(text[2:], " \t\r\n")
	head := strings.ToLower(rest)
	if len(head) < len("cause") {
		if strings.HasPrefix("cause", head) {
			return markerOpen
		}
		return markerNot
	}
	if !strings.HasPrefix(head, "cause") {
		return markerNot
	}
	rest = strings.TrimLeft(rest[len("cause"):], " \t\r\n")
	if rest == "" {
		return markerOpen
	}
	if rest[0] != ':' {
		return markerNot
	}
	body := rest[1:]
	if strings.Contains(body, "[") {
		return markerNot
	}
	if j := strings.Index(body, "]"); j >= 0 {
		if j == len(body)-1 {
			return markerOpen
		}
		return markerNot
	}
	return markerOpen
}
