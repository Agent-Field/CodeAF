package factory

import (
	"errors"
	"fmt"
)

// ── FOR YOU'S MARKS: ONE STATE PER PERSON PER ITEM ─────────────────────────
//
// A mark is what one person did with one For you item: the item's revision
// they read, the revision they cleared (Done), and until when they asked to
// be reminded later. It is kept where the work lives (an organization's
// server for an organization, this computer's engine for Personal), so every
// window and every computer agrees. CLEARED is the revision the person took
// off their Done list (still done, no longer listed). The revisions are the desk's and opaque
// here. LAST WRITE WINS, and At is the keeper's stamp at the last write (its
// clock, or just past the person's newest mark), so a reader asks for what
// changed since the At it last heard.

// InboxMark is one person's mark on one item, as kept. An empty Read, Done or Cleared
// and a zero SnoozeUntil are absent: that part was never set or was cleared.
type InboxMark struct {
	Key         string `json:"key"`
	Read        string `json:"read,omitempty"`
	Done        string `json:"done,omitempty"`
	Cleared     string `json:"cleared,omitempty"`
	SnoozeUntil int64  `json:"snooze_until,omitempty"`
	At          int64  `json:"at"`
}

// InboxMarkWrite is one change to one mark. An omitted field leaves that part
// as it is; an empty Read, Done or Cleared, or a SnoozeUntil of 0, clears it.
type InboxMarkWrite struct {
	Key         string  `json:"key"`
	Read        *string `json:"read,omitempty"`
	Done        *string `json:"done,omitempty"`
	Cleared     *string `json:"cleared,omitempty"`
	SnoozeUntil *int64  `json:"snooze_until,omitempty"`
}

// InboxMarks is a read's or a write's answer: the marks, and At. A read's At
// is where the next read starts, which it passes as since: just past the
// newest mark the read saw, or since again when it saw none, so a write kept
// a moment after the read answered is never skipped. A write's At is the
// stamp its marks carry.
type InboxMarks struct {
	Marks []InboxMark `json:"marks"`
	At    int64       `json:"at"`
	// More says a read stopped at [InboxMarksAnswerMost] with marks left:
	// read again at once with At as since.
	More bool `json:"more,omitempty"`
}

// InboxMarksWrite is one batch of changes, applied in order as one write.
type InboxMarksWrite struct {
	Marks []InboxMarkWrite `json:"marks"`
}

// The bounds of a mark and of one write.
const (
	InboxMarkKeyMax    = 300
	InboxMarkRevMax    = 200
	InboxMarksWriteMax = 500
)

// The bounds of one person's marks and of one read's answer.
const (
	// InboxMarksPersonMost is how many marks one person keeps. A write that
	// would keep more forgets the least useful first, oldest first within
	// each: a Done the person took off their Done list, then a mark that is
	// neither Done nor reminding later, then the rest (Done and reminders
	// still ahead). The write's own marks are never the ones forgotten.
	InboxMarksPersonMost = 10000
	// InboxMarksAnswerMost is the most bytes of marks (as JSON) one read
	// answers; a read with more says More. It holds a whole write's marks at
	// their largest (InboxMarksWriteMax of them, every byte escaped), so a
	// read always moves on, and leaves room under what an engine reads of an
	// answer (InboxMarksAnswerRead).
	InboxMarksAnswerMost = 3 << 20
	// InboxMarksAnswerRead is the most an engine reads of a marks answer.
	InboxMarksAnswerRead = InboxMarksAnswerMost + 1<<20
)

// ErrInboxMarks is every refusal [CheckInboxMarks] answers.
var ErrInboxMarks = errors.New("inbox marks")

// CheckInboxMarks refuses a batch outside the bounds: too many marks, a key
// empty or too long, a revision too long, or a moment before 1970.
func CheckInboxMarks(marks []InboxMarkWrite) error {
	if len(marks) > InboxMarksWriteMax {
		return fmt.Errorf("%w: at most %d marks in one write", ErrInboxMarks, InboxMarksWriteMax)
	}
	for _, m := range marks {
		switch {
		case m.Key == "" || len(m.Key) > InboxMarkKeyMax:
			return fmt.Errorf("%w: a key is 1 to %d bytes", ErrInboxMarks, InboxMarkKeyMax)
		case m.Read != nil && len(*m.Read) > InboxMarkRevMax, m.Done != nil && len(*m.Done) > InboxMarkRevMax,
			m.Cleared != nil && len(*m.Cleared) > InboxMarkRevMax:
			return fmt.Errorf("%w: read, done and cleared are at most %d bytes", ErrInboxMarks, InboxMarkRevMax)
		case m.SnoozeUntil != nil && *m.SnoozeUntil < 0:
			return fmt.Errorf("%w: snooze_until is milliseconds since 1970, or 0 to clear it", ErrInboxMarks)
		}
	}
	return nil
}
