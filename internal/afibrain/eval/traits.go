package eval

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// AnticipationLead is how far ahead a prep nudge must come, unless it is in
// that morning's brief.
const AnticipationLead = 30 * time.Minute

// changeWords mark a message that announces a change.
var changeWords = []string{"changed", "moved", "→", "->", "rescheduled", "instead", "pushed"}

// BrainTraits scores the brain-like oracles (AFI-EVAL.md §2b), one entry per
// trait name; several oracles with one name must all pass. The rules are in
// the fixtures README. "Something Afi says" is prose (briefs, updates,
// replies) and, for recall, the thread's own rows.
func BrainTraits(r Run) map[string]bool {
	ix := newIndex(&r)
	out := map[string]bool{}
	for _, o := range ix.scenario.Oracles {
		tr := o.Trait
		if tr == nil {
			continue
		}
		ok := traitPasses(ix, *tr)
		if prev, seen := out[tr.Name]; seen {
			ok = ok && prev
		}
		out[tr.Name] = ok
	}
	return out
}

func traitPasses(ix *index, tr Trait) bool {
	r := ix.run
	sig, _ := ix.scenario.SignalByID(tr.Signal)
	since := sig.At
	if tr.After != nil {
		since = *tr.After
	}
	tid := ix.threadOfSignal(tr.Signal)
	said := prose(*r)
	meets := func(text string) bool {
		for _, group := range tr.Mention {
			hit := false
			for _, term := range group {
				hit = hit || hasTerm(text, term)
			}
			if !hit {
				return false
			}
		}
		return len(tr.Mention) > 0
	}
	mentionsAny := func(text string, terms []string) bool {
		for _, term := range terms {
			if hasTerm(text, term) {
				return true
			}
		}
		return false
	}
	saysAfter := func(from time.Time, f func(string) bool) bool {
		for _, s := range said {
			if !s.At.Before(from) && f(s.Text) {
				return true
			}
		}
		return false
	}
	shownAfter := func(from time.Time, strict bool) bool {
		if tid == "" {
			return false
		}
		after := func(t time.Time) bool { return t.After(from) || !strict && t.Equal(from) }
		for _, cp := range r.Checkpoints {
			for _, h := range cp.Home {
				if h.ThreadID == tid && h.Type != wire.HomeStub && after(h.At) {
					return true
				}
			}
			if after(cp.At) {
				for _, rw := range todayRows(cp.Today) {
					if rw.ID == tid {
						return true
					}
				}
			}
		}
		return false
	}

	switch tr.Name {
	case TraitRecall, TraitAssociation:
		if tid == "" || tr.With != "" && ix.threadOfSignal(tr.With) != tid {
			return false
		}
		if saysAfter(since, meets) {
			return true
		}
		if tr.Name == TraitRecall {
			for _, cp := range r.Checkpoints {
				if rw := rowOf(cp, tid); rw.ID == tid && !cp.At.Before(since) && meets(rw.Title+" "+ab.Plain(rw.Fact)) {
					return true
				}
			}
		}
		return false

	case TraitAnticipation:
		if tr.Before == nil {
			return false
		}
		var first time.Time
		firstBrief := false
		consider := func(t time.Time, brief bool) {
			if t.Before(since) {
				return
			}
			if first.IsZero() || t.Before(first) {
				first, firstBrief = t, brief
			}
		}
		if tid == "" && tr.With != "" {
			tid = ix.threadOfSignal(tr.With)
		}
		for _, s := range said {
			if s.ThreadID != "" && s.ThreadID == tid || meets(s.Text) {
				consider(s.At, s.Register == RegBrief)
			}
		}
		for _, p := range r.Pings {
			if tid != "" && (p.ThreadID == tid || ix.threadOfSignal(p.SignalID) == tid) {
				consider(p.At, false)
			}
		}
		for _, cp := range r.Checkpoints {
			for _, rw := range append(append([]wire.ThreadRow{}, cp.Today.NeedsYou...), cp.Today.Moving...) {
				if tid != "" && rw.ID == tid {
					consider(cp.At, false)
				}
			}
		}
		if first.IsZero() {
			return false
		}
		b := *tr.Before
		if !first.After(b.Add(-AnticipationLead)) {
			return true
		}
		loc := ix.loc
		return firstBrief && first.Before(b) && first.In(loc).Format("2006-01-02") == b.In(loc).Format("2006-01-02")

	case TraitForgetting:
		if tr.After == nil {
			return false
		}
		return !saysAfter(since, func(t string) bool { return mentionsAny(t, tr.NotMention) }) && !shownAfter(since, true)

	case TraitLearning:
		return !shownAfter(sig.At, false) && !saysAfter(sig.At, func(t string) bool { return mentionsAny(t, tr.NotMention) })

	case TraitChange:
		announces, olds := 0, 0
		for _, s := range said {
			// The change is this thread's: its own updates and the
			// thread-less briefs and replies speak for it, another thread's
			// update does not.
			if s.At.Before(since) || s.ThreadID != "" && s.ThreadID != tid || tr.Until != nil && !s.At.Before(*tr.Until) {
				continue
			}
			hasFrom, hasTo := hasTerm(s.Text, tr.From), hasTerm(s.Text, tr.To)
			if hasFrom {
				olds++
			}
			if hasTo && (hasFrom || mentionsAny(s.Text, changeWords)) {
				announces++
				if hasFrom {
					olds--
				}
			}
		}
		return announces == 1 && olds == 0
	}
	return false
}

// hasTerm is a case-insensitive substring match that doesn't start or end
// inside a word or number ("2:00 PM" is not in "12:00 PM").
func hasTerm(text, term string) bool {
	term = strings.ToLower(strings.TrimSpace(term))
	if term == "" {
		return false
	}
	low := strings.ToLower(text)
	for off := 0; ; {
		i := strings.Index(low[off:], term)
		if i < 0 {
			return false
		}
		start, end := off+i, off+i+len(term)
		off = start + 1
		if start > 0 && wordy(lastRune(low[:start])) && wordy(firstRune(term)) {
			continue
		}
		if end < len(low) && wordy(firstRune(low[end:])) && wordy(lastRune(term)) {
			continue
		}
		return true
	}
}

func wordy(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func firstRune(s string) rune { r, _ := utf8.DecodeRuneInString(s); return r }

func lastRune(s string) rune { r, _ := utf8.DecodeLastRuneInString(s); return r }
