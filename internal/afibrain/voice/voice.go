// Package voice is Afi's voice. Afi talks to you like a chief of staff: a
// morning brief, short timely updates, answers when you ask. Behind every
// message is a Topic that holds the current truth, so Afi never repeats a
// stale fact, never re-asks, and can always say where things stand.
//
// Two registers:
//   - Prose (LintProse, LintReply): the brief, updates, thread posts and
//     replies. Natural sentences, first person, a point of view. Only the hard
//     rules apply: no superseded fact, no re-asking or nagging, no read
//     receipts, no wall of text.
//   - Typed rows (Lint on an Item): thread rows and the aside. One short line,
//     numbers and names as Refs, deltas instead of recaps.
//
// A composed message that fails is recomposed once, then replaced by
// Fallback, a template line that always passes.
//
// Design: AFI-ARCHITECTURE.md §7.
package voice

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Limits.
const (
	MaxWords       = 14  // head
	MaxDetailWords = 40  // detail, behind a disclosure
	MaxReplyWords  = 120 // a conversation reply, unless the person asked for detail
)

// Violation is one broken rule, V1 to V9.
type Violation struct {
	Rule string
	Msg  string
}

func (v Violation) String() string { return v.Rule + ": " + v.Msg }

// LintContext is what the view around an Item already holds.
type LintContext struct {
	// Shown are plain fact values already shown in this view (V7).
	Shown []string
	// Superseded are values of facts superseded on this Topic (V8).
	Superseded []string
	// ShownRev is the fact revision the person last saw; Changed holds the
	// slots changed since it. A nil Changed means the person has not seen the
	// Topic, so a delta may state any slot (V6).
	ShownRev int64
	Changed  map[string]bool
	// MaxWords and MaxDetailWords override the defaults when set.
	MaxWords       int
	MaxDetailWords int
}

var banned = []string{
	"let me know once you've read",
	"let me know when you've read",
	"please confirm you've read",
	"just checking in",
	"as i mentioned",
	"i hope this",
	"i wanted to let you know",
	"feel free to",
	"urgent:",
	"please let me know",
}

// Openers that delay the point. First person is fine ("I'd take AC342").
var openers = map[string]bool{
	"hi": true, "hello": true, "hey": true, "just": true, "here's": true,
}

// Patterns that must be Refs, not text (V5), in the order they are checked.
var refPatterns = []struct {
	kind ab.RefKind
	re   *regexp.Regexp
}{
	{ab.RefMoney, regexp.MustCompile(`(?:US\$|C\$|\$|€|£)\s?\d[\d,]*(?:\.\d+)?`)},
	{ab.RefTime, regexp.MustCompile(`\b\d{1,2}(?::\d{2})?\s?(?:am|pm|AM|PM)\b`)},
	{ab.RefTime, regexp.MustCompile(`\b\d{1,2}:\d{2}\b`)},
	{ab.RefFlight, regexp.MustCompile(`\b[A-Z]{2}\d{2,4}\b`)},
	{ab.RefBooking, regexp.MustCompile(`\b[A-Z0-9]{6}\b`)},
	{ab.RefHandle, regexp.MustCompile(`(?:^|[^\w@])(@\w+)`)},
}

var (
	wordRe  = regexp.MustCompile(`[\p{L}\p{N}']+`)
	clockRe = regexp.MustCompile(`^(\d{1,2}:\d{2})\s?(?:am|pm)?\b`)
)

// Lint checks an Item against the composer contract (rules V1–V9).
func Lint(it ab.Item, ctx LintContext) []Violation {
	maxW, maxD := ctx.MaxWords, ctx.MaxDetailWords
	if maxW <= 0 {
		maxW = MaxWords
	}
	if maxD <= 0 {
		maxD = MaxDetailWords
	}
	var vs []Violation
	add := func(rule, f string, a ...any) { vs = append(vs, Violation{rule, fmt.Sprintf(f, a...)}) }
	headText := ab.Plain(it.Head)
	all := headText + "\n" + ab.Plain(it.Detail)

	// V1 one line.
	if strings.ContainsAny(headText, "\r\n") {
		add("V1", "head must be one line")
	}
	if n := Words(it.Head); n == 0 {
		add("V1", "head is empty")
	} else if n > maxW {
		add("V1", "head has %d words, max %d", n, maxW)
	}
	if n := Words(it.Detail); n > maxD {
		add("V1", "detail has %d words, max %d", n, maxD)
	}

	// V2 banned phrases.
	low := normalize(all)
	for _, b := range banned {
		if strings.Contains(low, b) {
			add("V2", "banned phrase %q", b)
		}
	}

	// V3 hedging.
	segs := append(append([]ab.Segment{}, it.Head...), it.Detail...)
	if msg := hedges(segs); msg != "" {
		add("V3", "%s", msg)
	}

	// V4 conclusion first.
	if len(it.Head) > 0 && it.Head[0].Ref == nil {
		f := strings.Fields(normalize(it.Head[0].Text))
		if len(f) > 0 {
			w := strings.TrimRight(f[0], ",.!:;")
			if openers[w] || f[0] == "so," {
				add("V4", "head opens with %q; open with the subject or the change", f[0])
			}
		}
	}

	// V5 numbers and names as Refs.
	for _, s := range segs {
		if s.Ref == nil {
			for _, m := range refsInText(s.Text) {
				add("V5", "%s %q in text; make it a Ref", m.kind, m.value)
			}
		}
	}

	// V6 deltas, not recaps.
	if it.Kind == ab.ItemDelta && ctx.Changed != nil && !ctx.Changed[it.Slot] {
		add("V6", "slot %q has not changed since the person last looked", it.Slot)
	}

	// V7 no repeating a fact already shown; V8 no superseded value.
	for _, v := range ctx.Shown {
		if repeats(all, v, it) {
			add("V7", "%q is already shown", v)
		}
	}
	for _, v := range ctx.Superseded {
		if repeats(all, v, it) {
			add("V8", "%q is superseded", v)
		}
	}

	// V9 links named by what they are.
	for _, l := range it.Links {
		label := strings.TrimSpace(normalize(l.Label))
		switch {
		case vagueLabels[label]:
			add("V9", "link label %q does not say what it is", l.Label)
		case strings.Contains(label, "://") || strings.HasPrefix(label, "www.") || (l.Target != "" && label == normalize(l.Target)):
			add("V9", "link label %q is a bare URL", l.Label)
		}
	}
	return vs
}

var vagueLabels = map[string]bool{"": true, "here": true, "this": true, "link": true, "click here": true, "click": true, "this link": true}

// LintReply checks a conversation reply. It is LintProse in the Reply
// register; the length rule reports as V1 for older callers.
func LintReply(text string, superseded []string, detailAsked bool) []Violation {
	vs := LintProse(text, Reply, ProseContext{Superseded: superseded, DetailAsked: detailAsked})
	for i := range vs {
		if vs[i].Rule == "P1" {
			vs[i].Rule = "V1"
		}
	}
	return vs
}

// Words counts the words in a line; a Ref counts as one word, punctuation
// such as "→" or "·" as none.
func Words(segs []ab.Segment) int {
	n := 0
	for _, s := range segs {
		if s.Ref != nil {
			n++
			continue
		}
		n += countWords(s.Text)
	}
	return n
}

func countWords(s string) int {
	n := 0
	for _, f := range strings.Fields(s) {
		if strings.IndexFunc(f, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
			n++
		}
	}
	return n
}

func normalize(s string) string {
	return strings.ToLower(strings.NewReplacer("’", "'", "‘", "'", "ʼ", "'").Replace(s))
}

type refMatch struct {
	kind  ab.RefKind
	value string
}

// refsInText finds values in plain text that must be Refs. Each span is
// reported once, by the first pattern that claims it.
func refsInText(s string) []refMatch {
	var out []refMatch
	b := []byte(s)
	for _, p := range refPatterns {
		for _, loc := range p.re.FindAllSubmatchIndex(b, -1) {
			start, end := loc[0], loc[1]
			if len(loc) >= 4 && loc[2] >= 0 { // handle: the captured @name
				start, end = loc[2], loc[3]
			}
			v := string(b[start:end])
			if p.kind == ab.RefBooking && !(strings.ContainsAny(v, "0123456789") && strings.IndexFunc(v, unicode.IsLetter) >= 0) {
				continue
			}
			if strings.TrimSpace(v) == "" {
				continue
			}
			out = append(out, refMatch{p.kind, v})
			for i := start; i < end; i++ {
				b[i] = ' '
			}
		}
	}
	return out
}

var hedgeWords = map[string]bool{"might": true, "may": true, "perhaps": true, "possibly": true, "seems": true, "unverified": true}

var hedgePairs = [][2]string{{"i", "think"}, {"not", "sure"}, {"couldn't", "verify"}}

var stopwords = map[string]bool{
	"it": true, "it's": true, "this": true, "that": true, "there": true, "i": true, "we": true, "you": true,
	"they": true, "so": true, "and": true, "but": true, "or": true, "the": true, "a": true, "an": true,
	"be": true, "is": true, "was": true, "to": true, "of": true, "all": true, "something": true,
	"everything": true, "anything": true,
}

const refToken = "\x00ref"

// hedges allows at most one hedge, and only next to the thing it hedges
// ("seat unverified", "gate might change").
func hedges(segs []ab.Segment) string {
	var toks []string
	for _, s := range segs {
		if s.Ref != nil {
			toks = append(toks, refToken)
			continue
		}
		toks = append(toks, wordRe.FindAllString(normalize(s.Text), -1)...)
	}
	type span struct{ from, to int }
	var found []span
	for i := 0; i < len(toks); i++ {
		if i+1 < len(toks) {
			pair := false
			for _, p := range hedgePairs {
				if toks[i] == p[0] && toks[i+1] == p[1] {
					pair = true
				}
			}
			if pair {
				found = append(found, span{i, i + 1})
				i++
				continue
			}
		}
		if hedgeWords[toks[i]] {
			if toks[i] == "may" && i+1 < len(toks) && toks[i+1] != refToken && unicode.IsDigit(rune(toks[i+1][0])) {
				continue // the month: "May 3"
			}
			found = append(found, span{i, i})
		}
	}
	switch len(found) {
	case 0:
		return ""
	case 1:
		names := func(i int) bool {
			if i < 0 || i >= len(toks) {
				return false
			}
			return toks[i] == refToken || (!stopwords[toks[i]] && !hedgeWords[toks[i]])
		}
		if names(found[0].from-1) || names(found[0].to+1) {
			return ""
		}
		return "a hedge must name what is unverified (\"seat unverified\")"
	}
	return fmt.Sprintf("%d hedges; at most one", len(found))
}

// repeats reports whether value v appears in text, other than as the from
// side of a delta ("A → B" where A is the delta's From). A clock time also
// matches its bare form: "2:30 PM" catches "the 2:30".
func repeats(text, v string, it ab.Item) bool {
	v = strings.TrimSpace(normalize(v))
	if v == "" {
		return false
	}
	low := []byte(normalize(text))
	fromSide := it.Kind == ab.ItemDelta && v == strings.TrimSpace(normalize(it.From))
	variants := []string{v}
	if m := clockRe.FindStringSubmatch(v); m != nil && m[1] != v {
		variants = append(variants, m[1])
	}
	for _, variant := range variants {
		for off := 0; ; {
			i := strings.Index(string(low[off:]), variant)
			if i < 0 {
				break
			}
			start, end := off+i, off+i+len(variant)
			off = end
			if !bounded(low, start, end) {
				continue
			}
			rest := strings.TrimLeft(string(low[end:]), " ")
			if fromSide && (strings.HasPrefix(rest, "→") || strings.HasPrefix(rest, "->")) {
				for k := start; k < end; k++ { // a bare form inside it is the from side too
					low[k] = ' '
				}
				continue
			}
			return true
		}
	}
	return false
}

func bounded(b []byte, start, end int) bool {
	alnum := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' }
	return (start == 0 || !alnum(b[start-1]) || !alnum(b[start])) && (end >= len(b) || !alnum(b[end]) || !alnum(b[end-1]))
}
