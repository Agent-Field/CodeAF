package thread

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/session"
)

// ReadStep is one finished round of a step's chat at path, as the worker sends
// it to the factory ([factory.StepConversation]): every line in order, the
// step's tool calls included (a step's work is mostly its calls), bounded by
// [factory.BoundStepConversation]. A missing or empty chat has no lines. A
// line's clock is the journal's own, matched back by its words as [Read]
// does; a line the journal kept no clock for has none.
func ReadStep(path, step string, round int) factory.StepConversation {
	out := factory.StepConversation{Step: step, Round: round}
	path = strings.TrimSpace(path)
	if path == "" {
		out.Entries = []factory.StepEntry{}
		return out
	}
	clocks := messageClocks(path)
	next := 0
	for _, entry := range wholeRecord(session.ReadTranscript(path)) {
		e, ok := stepEntry(entry)
		if !ok {
			continue
		}
		if entry.Steer != nil && !entry.Steer.At.IsZero() {
			e.At = entry.Steer.At
		} else if e.Role != "tool" {
			if i := matchClock(clocks, next, entry.Text); i >= 0 {
				e.At = clocks[i].at
				next = i + 1
			}
		}
		out.Entries = append(out.Entries, e)
	}
	return factory.BoundStepConversation(out)
}

// wholeRecord is the record's earlier region followed by its live tail, so a
// compacted chat is one conversation rather than two copies ([spoken]).
func wholeRecord(rec session.Record) []session.DisplayEntry {
	entries := rec.Entries
	if rec.Floor >= 0 && rec.Floor <= len(rec.Entries) {
		entries = rec.Entries[rec.Floor:]
		if len(rec.Earlier) > 0 {
			all := make([]session.DisplayEntry, 0, len(rec.Earlier)+len(entries))
			all = append(all, rec.Earlier...)
			entries = append(all, entries...)
		}
	}
	return entries
}

// stepEntry is one display entry in the factory's words, or false for a line
// that is not one: a compaction note, or an empty line.
func stepEntry(entry session.DisplayEntry) (factory.StepEntry, bool) {
	if entry.Tool != "" {
		text := strings.TrimSpace(entry.Caption)
		if text == "" {
			text = strings.TrimSpace(entry.Hint)
		}
		return factory.StepEntry{Role: "tool", Tool: entry.Tool, Text: text}, true
	}
	text := strings.TrimSpace(entry.Text)
	if text == "" {
		return factory.StepEntry{}, false
	}
	switch entry.Role {
	case "user":
		return factory.StepEntry{Role: "user", Text: text}, true
	case "assistant":
		return factory.StepEntry{Role: "agent", Text: text}, true
	case "aside":
		return factory.StepEntry{Role: "aside", Text: text}, true
	}
	return factory.StepEntry{}, false
}
