// Package home is the pure decision logic for Afi's home chat and the
// right-hand desk (option C): a thread row's urgency dot and desk group, its
// one key fact and deadline label, how rows group in a rundown, which
// changes enter the home chat, how a live row re-anchors, and the spoken
// lead-in and rundown lines. No store, no I/O.
//
// Design: AFI-ARCHITECTURE.md §1 "The home chat" and "The right-hand desk
// hosts threads".
package home

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	_ "github.com/Agent-Field/codeaf/internal/afibrain/kinds" // slot order and kind titles
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
)

// Urgency windows.
const (
	// UrgentWithin: a thread that needs you and is due within this is red.
	UrgentWithin = 2 * time.Hour
	// StuckAfter: a thread that needs you, whose Ask has been open this long
	// and whose deadline has passed, is red.
	StuckAfter = 72 * time.Hour
)

// Dots: a thread row's urgency.
const (
	DotRed     = "red"
	DotGold    = "gold"
	DotWorking = "working"
	DotBlue    = "blue"
	DotGray    = "gray"
)

// Desk groups.
const (
	GroupNeedsYou = "needs_you"
	GroupRunning  = "running"
	GroupWaiting  = "waiting"
	GroupDone     = "done"
)

// Dot is a thread's urgency dot and its hover word, first match wins:
//   - red "urgent": needs you (waiting_you) and due within UrgentWithin;
//   - gold "needs you": waiting_you;
//   - working "Afi is working": Afi is working on it;
//   - blue "waiting on @x": waiting_others or scheduled (x is Next.Owner);
//   - gray "for your info": anything else, terminal states included.
//
// Dot cannot see when an Ask opened, so a stuck thread needs DotWithAsk.
func Dot(t ab.Topic, working bool, now time.Time) (dot string, word string) {
	return DotWithAsk(t, working, nil, now)
}

// DotWithAsk is Dot when the caller knows when the oldest open Ask opened.
// A thread is also red when it is stuck: it needs you, its Ask has been open
// longer than StuckAfter and its deadline has passed.
func DotWithAsk(t ab.Topic, working bool, askOpenedAt *time.Time, now time.Time) (dot string, word string) {
	if !t.State.Open() {
		return DotGray, "for your info"
	}
	if t.State == ab.StateWaitingYou {
		if d := t.DeadlineAt; d != nil {
			soon := !d.Before(now) && d.Sub(now) <= UrgentWithin
			stuck := d.Before(now) && askOpenedAt != nil && now.Sub(*askOpenedAt) > StuckAfter
			if soon || stuck {
				return DotRed, "urgent"
			}
		}
		return DotGold, "needs you"
	}
	if working {
		return DotWorking, "Afi is working"
	}
	if t.State == ab.StateScheduled && t.Next.Owner == ab.OwnerMe {
		return DotBlue, "scheduled" // your own flight or talk, still to come
	}
	if t.State == ab.StateWaitingOthers || t.State == ab.StateScheduled {
		return DotBlue, "waiting on " + waitingOn(t.Next.Owner)
	}
	return DotGray, "for your info"
}

func waitingOn(owner string) string {
	h := strings.TrimPrefix(strings.TrimSpace(owner), "@")
	if h == "" || h == ab.OwnerMe || h == ab.OwnerAfi || strings.ContainsAny(h, " \t\r\n") {
		return "others"
	}
	return "@" + h
}

// DeskGroup maps a thread to its desk group: terminal → done, waiting_you →
// needs_you, Afi working → running, anything else open → waiting.
func DeskGroup(t ab.Topic, working bool) string {
	switch {
	case !t.State.Open():
		return GroupDone
	case t.State == ab.StateWaitingYou:
		return GroupNeedsYou
	case working:
		return GroupRunning
	}
	return GroupWaiting
}

// Fact is the thread's one key fact: the first current slot in the kind's
// slot order, else the next step, else the status line. Fact cannot see the
// open Ask's question; FactWithAsk can.
func Fact(t ab.Topic) []ab.Segment { return FactWithAsk(t, nil) }

// FactWithAsk is Fact when the thread has an open Ask: its question wins.
func FactWithAsk(t ab.Topic, question []ab.Segment) []ab.Segment {
	if len(question) > 0 {
		return question
	}
	for _, slot := range ab.Default.Kind(t.Kind).Slots {
		if f, ok := t.CurrentFact(slot); ok && strings.TrimSpace(f.Value) != "" {
			return segments(f.Value)
		}
	}
	if strings.TrimSpace(t.Next.Step) != "" {
		return segments(t.Next.Step)
	}
	return t.Status
}

// Values the voice lint wants as Refs, in the order they claim text.
var refPatterns = []struct {
	kind ab.RefKind
	re   *regexp.Regexp
}{
	{ab.RefMoney, regexp.MustCompile(`(?:US\$|C\$|\$|€|£)\s?\d[\d,]*(?:\.\d+)?`)},
	{ab.RefTime, regexp.MustCompile(`\b\d{1,2}(?::\d{2})?\s?(?:am|pm|AM|PM)\b`)},
	{ab.RefTime, regexp.MustCompile(`\b\d{1,2}:\d{2}\b`)},
	{ab.RefFlight, regexp.MustCompile(`\b[A-Z]{2}\d{2,4}\b`)},
	{ab.RefBooking, regexp.MustCompile(`\b[A-Z0-9]{6}\b`)},
	{ab.RefHandle, regexp.MustCompile(`@\w+`)},
}

// Segments renders one line of text as segments, with money, times,
// flights, booking codes and handles made Refs (an Ask's question on a row).
func Segments(s string) []ab.Segment { return segments(s) }

// segments renders one line of text as segments, with money, times,
// flights, booking codes and handles made Refs.
func segments(s string) []ab.Segment {
	s = strings.Join(strings.Fields(s), " ")
	type span struct {
		start, end int
		kind       ab.RefKind
	}
	var spans []span
	claimed := make([]bool, len(s))
	for _, p := range refPatterns {
		for _, loc := range p.re.FindAllStringIndex(s, -1) {
			free := true
			for i := loc[0]; i < loc[1]; i++ {
				free = free && !claimed[i]
			}
			if !free {
				continue
			}
			for i := loc[0]; i < loc[1]; i++ {
				claimed[i] = true
			}
			spans = append(spans, span{loc[0], loc[1], p.kind})
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	var out []ab.Segment
	pos := 0
	for _, sp := range spans {
		if sp.start > pos {
			out = append(out, ab.T(s[pos:sp.start]))
		}
		out = append(out, ab.R(sp.kind, s[sp.start:sp.end]))
		pos = sp.end
	}
	if pos < len(s) {
		out = append(out, ab.T(s[pos:]))
	}
	return out
}

// Deadline is a row's deadline and its short label.
type Deadline struct {
	At    time.Time `json:"at"`
	Label string    `json:"label"`
}

// DeadlineLabel labels the thread's deadline in loc: "by 4:20 pm" today,
// the weekday ("Tue") within the next 6 days, else the date ("Dec 9").
// It returns nil when the thread has no deadline.
func DeadlineLabel(t ab.Topic, now time.Time, loc *time.Location) *Deadline {
	if t.DeadlineAt == nil {
		return nil
	}
	if loc == nil {
		loc = now.Location()
	}
	d, n := t.DeadlineAt.In(loc), now.In(loc)
	day := func(x time.Time) time.Time { return time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, loc) }
	ahead := int(math.Round(day(d).Sub(day(n)).Hours() / 24)) // DST days are 23 or 25 h
	label := d.Format("Jan 2")
	switch {
	case ahead == 0:
		label = "by " + d.Format("3:04 pm")
	case ahead > 0 && ahead < 7:
		label = d.Format("Mon")
	}
	return &Deadline{At: *t.DeadlineAt, Label: label}
}

// RowInput is one thread row as the home chat groups and speaks it.
type RowInput struct {
	ID         string
	Title      string
	Dot        string
	DeadlineAt *time.Time
	// Changed is true when the thread changed since the person last saw it.
	Changed bool
	// Superseded are values of the thread's superseded facts; they must
	// never be spoken.
	Superseded []string
}

// NewRow builds a RowInput from a Topic.
func NewRow(t ab.Topic, working bool, now time.Time) RowInput {
	dot, _ := Dot(t, working, now)
	return RowInput{ID: t.ID, Title: t.Title, Dot: dot, DeadlineAt: t.DeadlineAt,
		Changed: t.FactRev > t.ShownRev, Superseded: superseded(t)}
}

func superseded(t ab.Topic) []string {
	var out []string
	for _, f := range t.Facts {
		if !f.Current() && strings.TrimSpace(f.Value) != "" {
			out = append(out, f.Value)
		}
	}
	return out
}

// Group sorts rows into Needs you (red and gold: red first, then by
// deadline, undated last), Moving (blue, working, and gray rows that changed
// since seen, in input order) and the count of the "N for your info" fold.
func Group(rows []RowInput) (needsYou, moving []string, fyi int) {
	var needs []RowInput
	for _, r := range rows {
		switch {
		case r.Dot == DotRed || r.Dot == DotGold:
			needs = append(needs, r)
		case r.Dot == DotBlue || r.Dot == DotWorking || r.Changed:
			moving = append(moving, r.ID)
		default:
			fyi++
		}
	}
	sort.SliceStable(needs, func(i, j int) bool {
		a, b := needs[i], needs[j]
		if (a.Dot == DotRed) != (b.Dot == DotRed) {
			return a.Dot == DotRed
		}
		if a.DeadlineAt == nil || b.DeadlineAt == nil {
			return a.DeadlineAt != nil && b.DeadlineAt == nil
		}
		return a.DeadlineAt.Before(*b.DeadlineAt)
	})
	for _, r := range needs {
		needsYou = append(needsYou, r.ID)
	}
	return needsYou, moving, fyi
}

// Change is what happened to a thread, as the home chat gate sees it.
type Change struct {
	// NeedsYouNow: a new Ask, or the thread moved to waiting_you.
	NeedsYouNow bool
	// TimeCritical: the change can't wait for the next natural moment.
	TimeCritical bool
}

// Enters is the home chat's entry gate. A change enters only when the
// policy verdict is not skip and it needs you now, the thread was discussed
// in this chat, or the thread is critical and the change is time-critical.
// Everything else only advances the thread's unread count.
func Enters(change Change, t ab.Topic, discussed bool, verdict ab.Outcome) bool {
	if verdict == ab.OutcomeSkip {
		return false
	}
	return change.NeedsYouNow || discussed || (t.Importance == ab.ImportanceCritical && change.TimeCritical)
}

// LiveCard is a thread's live row in the home chat.
type LiveCard struct {
	ThreadID string
	Seq      int64
}

// Plan is what re-anchoring writes.
type Plan struct {
	StubSeq int64
	NewRow  bool
}

// Reanchor plans moving a thread's live row to the bottom of the chat: at
// most one live row per thread per chat, so an existing one becomes a stub
// and a new row is appended. A live card for another thread is ignored.
func Reanchor(existing *LiveCard, threadID string) Plan {
	p := Plan{NewRow: true}
	if existing != nil && existing.ThreadID == threadID {
		p.StubSeq = existing.Seq
	}
	return p
}

// LeadIn is the one spoken line above a re-anchored row: "Update on Boston
// trip:", or "Boston trip needs you:" when it needs you now. A title that is
// empty or would repeat a superseded value gives way to the kind ("the
// trip"). The line always passes voice.LintReply.
func LeadIn(t ab.Topic, change Change) string {
	name := title(t.Title, superseded(t))
	subject := name
	if name == "" {
		kind := strings.ToLower(ab.Default.Kind(t.Kind).Title)
		if kind == "" || kind == "topic" {
			kind = "thread"
		}
		name, subject = "the "+kind, "The "+kind
	}
	if change.NeedsYouNow {
		return subject + " needs you:"
	}
	return "Update on " + name + ":"
}

// maxTitleWords is the longest title spoken (titles are ≤ 6 words).
const maxTitleWords = 6

// title is a title fit to speak: one line, at most maxTitleWords words, and
// never repeating a superseded value. It returns "" when it can't be.
func title(s string, stale []string) string {
	w := strings.Fields(s)
	if len(w) > maxTitleWords {
		w = w[:maxTitleWords]
	}
	s = strings.Join(w, " ")
	if s == "" || len(voice.LintReply(s, stale, false)) > 0 {
		return ""
	}
	return s
}

// MaxRundownWords bounds the spoken rundown.
const MaxRundownWords = 60

// Rundown is the short spoken "What's new?" summary from current titles
// only: "2 need you: Boston trip, Uber expense. 1 moving: Northwind RFP.
// 3 for your info." Each group names at most three threads and counts the
// rest; a title that would repeat a superseded value is counted, not named.
func Rundown(rows []RowInput) string {
	needs, moving, fyi := Group(rows)
	byID := map[string]RowInput{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	for limit := 3; ; limit-- {
		var parts []string
		if len(needs) > 0 {
			verb := "need you"
			if len(needs) == 1 {
				verb = "needs you"
			}
			parts = append(parts, fmt.Sprintf("%d %s%s.", len(needs), verb, names(needs, byID, limit)))
		}
		if len(moving) > 0 {
			parts = append(parts, fmt.Sprintf("%d moving%s.", len(moving), names(moving, byID, limit)))
		}
		if fyi > 0 {
			parts = append(parts, fmt.Sprintf("%d for your info.", fyi))
		}
		if len(parts) == 0 {
			return "Nothing new."
		}
		line := strings.Join(parts, " ")
		if len(strings.Fields(line)) <= MaxRundownWords || limit == 0 {
			return line
		}
	}
}

// names is ": " and up to limit speakable titles, counting the rest, or ""
// when none can be spoken.
func names(ids []string, byID map[string]RowInput, limit int) string {
	var named []string
	for _, id := range ids {
		if len(named) == limit {
			break
		}
		if n := title(byID[id].Title, byID[id].Superseded); n != "" {
			named = append(named, n)
		}
	}
	rest := len(ids) - len(named)
	switch {
	case len(named) == 0:
		return ""
	case rest > 0:
		return ": " + strings.Join(named, ", ") + fmt.Sprintf(" and %d more", rest)
	}
	return ": " + strings.Join(named, ", ")
}
