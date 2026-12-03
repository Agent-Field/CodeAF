// Package phonehistory provides bounded, anchor-based views of an authorized history.
package phonehistory

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

const Version = 1
const MaxPage = 40

var ErrAnchor = errors.New("anchor_missing")

type Entry struct {
	ID        string    `json:"id"`
	Turn      string    `json:"turn,omitempty"`
	Kind      string    `json:"kind"`
	Author    string    `json:"author,omitempty"`
	Text      string    `json:"text,omitempty"`
	At        time.Time `json:"at,omitzero"`
	MessageID string    `json:"message_id,omitempty"`
	State     string    `json:"state,omitempty"`
	Truncated bool      `json:"truncated,omitempty"`
}

type Turn struct {
	ID     string `json:"id"`
	Anchor string `json:"anchor"`
	Day    string `json:"day,omitempty"`
}

type Page struct {
	V       int     `json:"v"`
	Entries []Entry `json:"entries"`
	Next    string  `json:"next,omitempty"`
}

type Index struct {
	V     int    `json:"v"`
	Turns []Turn `json:"turns"`
	Next  string `json:"next,omitempty"`
}

type Hit struct {
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	Container string    `json:"container,omitempty"`
	Space     string    `json:"space,omitempty"`
	Anchor    string    `json:"anchor,omitempty"`
	Author    string    `json:"author,omitempty"`
	Title     string    `json:"title,omitempty"`
	Excerpt   string    `json:"excerpt"`
	At        time.Time `json:"at,omitzero"`
}

type Search struct {
	V    int    `json:"v"`
	Hits []Hit  `json:"hits"`
	Next string `json:"next,omitempty"`
}

func Entries(entries []Entry, before, anchor, turn string, limit int) (Page, error) {
	end := len(entries)
	p := Page{V: Version, Entries: []Entry{}}
	if before != "" || anchor != "" || turn != "" {
		i := slices.IndexFunc(entries, func(e Entry) bool { return e.ID == before || e.ID == anchor || turn != "" && e.Turn == turn })
		if i < 0 {
			return p, ErrAnchor
		}
		end = i
		if before == "" {
			// Lay the requested entry or the beginning of the turn near the
			// start of the returned page so its following entries are visible.
			end = min(len(entries), i+max(1, limit-limit/4))
		}
	}
	start := max(0, end-limit)
	for _, e := range entries[start:end] {
		e.Truncated = len(e.Text) > 800
		e.Text = phonefeed.DisplayText(e.Text, 800)
		p.Entries = append(p.Entries, e)
	}
	if start > 0 {
		p.Next = entries[start].ID
	}
	return p, nil
}

func Turns(entries []Entry, before string, limit int) (Index, error) {
	seen := map[string]bool{}
	turns := make([]Turn, 0)
	for _, e := range entries {
		if e.Turn == "" || seen[e.Turn] {
			continue
		}
		seen[e.Turn] = true
		turn := Turn{ID: e.Turn, Anchor: e.ID}
		if !e.At.IsZero() {
			turn.Day = e.At.UTC().Format(time.DateOnly)
		}
		turns = append(turns, turn)
	}
	end := len(turns)
	p := Index{V: Version, Turns: []Turn{}}
	if before != "" {
		end = slices.IndexFunc(turns, func(t Turn) bool { return t.ID == before })
		if end < 0 {
			return p, ErrAnchor
		}
	}
	start := max(0, end-limit)
	p.Turns = turns[start:end]
	if start > 0 {
		p.Next = turns[start].ID
	}
	return p, nil
}

func Excerpt(text, query string) (string, bool) {
	lower := strings.ToLower(text)
	at := strings.Index(lower, query)
	if at < 0 {
		return "", false
	}
	// Case folding can change byte widths. Index by rune count before the
	// match so the original excerpt starts on a full character.
	skip := max(0, utf8.RuneCountInString(lower[:at])-35)
	for skip > 0 && text != "" {
		_, width := utf8.DecodeRuneInString(text)
		text = text[width:]
		skip--
	}
	return phonefeed.DisplayText(text, 280), true
}

func Limit(limit int) (int, bool) {
	if limit < 0 || limit > MaxPage {
		return 0, false
	}
	if limit == 0 {
		return 20, true
	}
	return limit, true
}
