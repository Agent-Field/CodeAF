package factory

import (
	"strings"
	"time"
	"unicode/utf8"
)

// StepConversation is one finished round of one step's conversation, as the
// runner that held the step read it from the round's own chat once the round
// ended. A step's chat is a file on the machine that ran it, so an
// organization's factory had only the manager's thread; the worker now sends
// each finished round's conversation in its report, and the factory keeps it
// per job, step and round (store.PutStepConversation).
//
// IT IS WHAT THE CHAT SAID, BOUNDED. Entries are the round's lines in order;
// Cut counts the oldest lines left out to keep the round within
// [StepConversationEntriesMost], and an entry whose text was shortened to
// [StepEntryTextMost] says Clipped. Nothing is summarized or made up.
type StepConversation struct {
	Step    string      `json:"step"`
	Round   int         `json:"round"`
	Entries []StepEntry `json:"entries"`
	// Cut is how many of the round's oldest lines were left out; absent when
	// none were.
	Cut int `json:"cut,omitempty"`
}

// StepEntry is one line of a step's round. Role is the line's speaker:
// "user" (the brief and every message the runner or a person put to the
// step), "agent" (the step's own replies), "tool" (one call the step made,
// with Tool naming it and Text its gloss) or "aside" (a line the session
// wrote itself, such as a task's completion note).
type StepEntry struct {
	// At is when the line was written, absent when the record kept no clock
	// for it.
	At      time.Time `json:"at,omitzero"`
	Role    string    `json:"role"`
	Text    string    `json:"text"`
	Tool    string    `json:"tool,omitempty"`
	Clipped bool      `json:"clipped,omitempty"`
}

// StepConversationEntriesMost is how many lines of one round a factory keeps;
// the newest are kept and the rest counted in [StepConversation.Cut].
const StepConversationEntriesMost = 400

// StepEntryTextMost is how many bytes of one line's text a factory keeps.
const StepEntryTextMost = 4000

// StepConversationsPerReport is how many finished rounds one worker report
// carries, so a report's body stays bounded however many rounds ended at once;
// the rest ride the next report.
const StepConversationsPerReport = 2

// StepEntryRoles are the words [StepEntry.Role] takes.
var StepEntryRoles = []string{"user", "agent", "tool", "aside"}

// BoundStepConversation keeps c within the factory's bounds: the newest
// [StepConversationEntriesMost] lines, each text at most [StepEntryTextMost]
// bytes of valid UTF-8. It never adds a line.
func BoundStepConversation(c StepConversation) StepConversation {
	out := StepConversation{Step: c.Step, Round: c.Round, Cut: max(0, c.Cut)}
	entries := c.Entries
	if len(entries) > StepConversationEntriesMost {
		out.Cut += len(entries) - StepConversationEntriesMost
		entries = entries[len(entries)-StepConversationEntriesMost:]
	}
	out.Entries = make([]StepEntry, 0, len(entries))
	for _, e := range entries {
		if len(e.Text) > StepEntryTextMost {
			cut := StepEntryTextMost
			for cut > 0 && !utf8.RuneStart(e.Text[cut]) {
				cut--
			}
			e.Text, e.Clipped = e.Text[:cut], true
		}
		e.Text = strings.ToValidUTF8(e.Text, "")
		out.Entries = append(out.Entries, e)
	}
	return out
}

// ValidStepConversation says whether c names a step and a round and carries
// only roles the factory knows, within bounds. A factory refuses a worker's
// report that carries one that is not.
func ValidStepConversation(c StepConversation) bool {
	if strings.TrimSpace(c.Step) == "" || c.Round < 1 || c.Cut < 0 || len(c.Entries) > StepConversationEntriesMost {
		return false
	}
	for _, e := range c.Entries {
		known := false
		for _, r := range StepEntryRoles {
			known = known || e.Role == r
		}
		if !known || len(e.Text) > StepEntryTextMost || !utf8.ValidString(e.Text) {
			return false
		}
	}
	return true
}
