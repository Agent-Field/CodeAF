package voice

import (
	"fmt"
	"strings"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	_ "github.com/Agent-Field/codeaf/internal/afibrain/kinds" // kind titles for Fallback
)

// NewItem is a Topic the person has not seen: "<title>: <status>", cut to
// MaxWords.
func NewItem(t ab.Topic) ab.Item {
	head := append(titleSegs(t), ab.T(": "))
	if len(t.Status) > 0 {
		head = append(head, t.Status...)
	} else {
		head = append(head, ab.T(stateLabel(t.State)))
	}
	return ab.Item{TopicID: t.ID, Kind: ab.ItemNew, Head: merge(truncate(head, MaxWords))}
}

// DeltaItem is "changed: <slot label> <from> → <to>". Values that look like
// money, a time, a flight, a booking code or a handle become Refs of that
// kind; others stay text. With no from value it reads "set: <slot> <to>".
func DeltaItem(t ab.Topic, slot, from, to string) ab.Item {
	label := strings.ReplaceAll(slot, "_", " ")
	var head []ab.Segment
	if strings.TrimSpace(from) == "" {
		head = append([]ab.Segment{ab.T("set: ")}, sanitize(label)...)
		head = append(head, ab.T(" "), guess(to))
	} else {
		head = append([]ab.Segment{ab.T("changed: ")}, sanitize(label)...)
		head = append(head, ab.T(" "), guess(from), ab.T(" → "), guess(to))
	}
	return ab.Item{TopicID: t.ID, Kind: ab.ItemDelta, Head: merge(head), Slot: slot, From: from, To: to}
}

// FoldItem is a count line: "Still open (2)", "Folded today (3)".
func FoldItem(label string, n int) ab.Item {
	return ab.Item{Kind: ab.ItemFold, Head: []ab.Segment{ab.T(fmt.Sprintf("%s (%d)", label, n))}}
}

// Fallback is the template line used when a composed Item fails Lint twice:
// "<title>: <state>". It always passes Lint with an empty LintContext: a
// title that would break a rule gives way to the kind's title, and that to
// "Topic".
func Fallback(t ab.Topic) ab.Item {
	state := ab.T(": " + stateLabel(t.State))
	room := MaxWords - Words([]ab.Segment{state})
	for _, title := range [][]ab.Segment{
		sanitize(t.Title),
		sanitize(ab.Default.Kind(t.Kind).Title),
	} {
		if Words(title) == 0 {
			continue
		}
		it := ab.Item{TopicID: t.ID, Kind: ab.ItemNew, Head: merge(append(truncate(title, room), state))}
		if len(Lint(it, LintContext{})) == 0 {
			return it
		}
	}
	return ab.Item{TopicID: t.ID, Kind: ab.ItemNew, Head: []ab.Segment{ab.T("Topic"), state}}
}

func titleSegs(t ab.Topic) []ab.Segment {
	if strings.TrimSpace(t.Title) != "" {
		return sanitize(t.Title)
	}
	return sanitize(ab.Default.Kind(t.Kind).Title)
}

func stateLabel(s ab.TopicState) string {
	switch s {
	case ab.StateActive:
		return "active"
	case ab.StateWaitingYou:
		return "needs you"
	case ab.StateWaitingOthers:
		return "waiting on others"
	case ab.StateScheduled:
		return "scheduled"
	case ab.StateResolved:
		return "done"
	case ab.StateExpired:
		return "expired"
	case ab.StateDismissed:
		return "dismissed"
	}
	return "open"
}

// guess makes a value a Ref when it holds something V5 wants as a Ref.
func guess(v string) ab.Segment {
	v = strings.TrimSpace(v)
	if m := refsInText(v); len(m) > 0 {
		return ab.R(m[0].kind, v)
	}
	return ab.T(v)
}

// sanitize turns plain text into one line of segments, with each word that
// V5 wants as a Ref made into one.
func sanitize(s string) []ab.Segment {
	var out []ab.Segment
	buf := ""
	for i, w := range strings.Fields(s) {
		if i > 0 {
			buf += " "
		}
		if m := refsInText(w); len(m) > 0 {
			if buf != "" {
				out = append(out, ab.T(buf))
			}
			buf = ""
			out = append(out, ab.R(m[0].kind, w))
			continue
		}
		buf += w
	}
	if buf != "" {
		out = append(out, ab.T(buf))
	}
	return out
}

// truncate keeps the first max words (a Ref is one word) and marks a cut with "…".
func truncate(segs []ab.Segment, max int) []ab.Segment {
	if Words(segs) <= max {
		return segs
	}
	var out []ab.Segment
	n := 0
	for _, s := range segs {
		if n >= max {
			break
		}
		if s.Ref != nil {
			out = append(out, s)
			n++
			continue
		}
		if w := countWords(s.Text); n+w <= max {
			out = append(out, s)
			n += w
			continue
		}
		var kept []string
		for _, f := range strings.Fields(s.Text) {
			if n >= max {
				break
			}
			kept = append(kept, f)
			n += countWords(f)
		}
		text := strings.Join(kept, " ")
		if strings.HasPrefix(s.Text, " ") {
			text = " " + text
		}
		out = append(out, ab.T(text))
	}
	return append(out, ab.T("…"))
}

// merge joins adjacent text segments and drops empty ones.
func merge(segs []ab.Segment) []ab.Segment {
	var out []ab.Segment
	for _, s := range segs {
		if s.Ref == nil && s.Text == "" {
			continue
		}
		if s.Ref == nil && len(out) > 0 && out[len(out)-1].Ref == nil {
			out[len(out)-1].Text += s.Text
			continue
		}
		out = append(out, s)
	}
	return out
}
