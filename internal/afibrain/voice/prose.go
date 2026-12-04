package voice

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Register is the kind of prose Afi is speaking. Afi talks like a chief of
// staff: a morning brief, short timely updates, answers when asked. Prose is
// natural: first person, connective words and a point of view ("I'd take
// AC342") are welcome. Only typed rows (thread rows, the aside) stay terse,
// and those go through Lint.
type Register int

const (
	// Brief is the morning brief: at most MaxBriefWords before its folds.
	Brief Register = iota
	// Update is a timely update or a post in a thread: at most
	// MaxUpdateSentences sentences.
	Update
	// Reply answers the person: at most MaxReplyWords unless they asked for
	// detail.
	Reply
)

// Prose limits.
const (
	MaxBriefWords      = 120
	MaxUpdateSentences = 2
)

// ProseContext is what the conversation around a message already holds.
type ProseContext struct {
	// Superseded are values that are no longer true (V8). Saying the change
	// once ("Changed: A → B") is allowed.
	Superseded []string
	// Asked are questions already put to the person, open or answered (P2).
	Asked []string
	// DetailAsked lifts the reply length limit.
	DetailAsked bool
}

// Phrases a chief of staff never says: read receipts, nags and filler.
var proseBanned = []string{
	"let me know once you've read",
	"let me know when you've read",
	"please confirm you've read",
	"please confirm you read",
	"just checking in",
	"just following up",
	"as i mentioned",
	"i hope this",
	"i wanted to let you know",
	"urgent:",
}

// workspaceWord is the engine's word for the folder the work happens in. People
// call it the project, so Afi never says it. Google Workspace is a product's
// name and stays sayable.
var workspaceWord = regexp.MustCompile(`(?i)(^|[^\pL])(google\s+)?workspaces?\b`)

// saysWorkspace reports whether text calls something a workspace.
func saysWorkspace(text string) bool {
	for _, m := range workspaceWord.FindAllStringSubmatch(text, -1) {
		if m[2] == "" {
			return true
		}
	}
	return false
}

var sentenceEnd = regexp.MustCompile(`[.!?]+(?:\s+|$)`)

// LintProse checks a message Afi speaks. The hard rules only:
//   - V2 no read receipts, nags or filler, and never "workspace" (say project);
//   - V8 no superseded fact, except as the from side of a change;
//   - P1 no wall of text (brief ≤ 120 words, update ≤ 2 sentences, reply ≤ 120 words);
//   - P2 no re-asking a question already put to the person;
//   - P3 no saying the same sentence twice.
func LintProse(text string, reg Register, ctx ProseContext) []Violation {
	var vs []Violation
	add := func(rule, f string, a ...any) { vs = append(vs, Violation{rule, fmt.Sprintf(f, a...)}) }
	low := normalize(text)
	for _, b := range proseBanned {
		if strings.Contains(low, b) {
			add("V2", "banned phrase %q", b)
		}
	}
	if saysWorkspace(text) {
		add("V2", "says %q; people say project", "workspace")
	}
	for _, v := range ctx.Superseded {
		if repeats(text, v, ab.Item{Kind: ab.ItemDelta, From: v}) {
			add("V8", "%q is superseded", v)
		}
	}
	sents := sentences(text)
	switch reg {
	case Brief:
		if n := countWords(text); n > MaxBriefWords {
			add("P1", "brief has %d words, max %d before folds", n, MaxBriefWords)
		}
	case Update:
		if n := len(sents); n > MaxUpdateSentences {
			add("P1", "update has %d sentences, max %d", n, MaxUpdateSentences)
		}
	case Reply:
		if n := countWords(text); n > MaxReplyWords && !ctx.DetailAsked {
			add("P1", "reply has %d words, max %d", n, MaxReplyWords)
		}
	}
	for _, s := range sents {
		if !strings.HasSuffix(strings.TrimSpace(s), "?") {
			continue
		}
		for _, q := range ctx.Asked {
			if sameQuestion(s, q) {
				add("P2", "re-asks %q", strings.TrimSpace(q))
				break
			}
		}
	}
	seen := map[string]bool{}
	for _, s := range sents {
		k := strings.Join(wordRe.FindAllString(normalize(s), -1), " ")
		if countWords(k) < 4 {
			continue
		}
		if seen[k] {
			add("P3", "says %q twice", strings.TrimSpace(s))
		}
		seen[k] = true
	}
	return vs
}

// sentences splits prose into sentences, keeping the end mark. A clock time
// or a decimal ("6:05", "1.5") never ends a sentence: the mark must be
// followed by space or the end.
func sentences(text string) []string {
	var out []string
	rest := strings.TrimSpace(text)
	for rest != "" {
		loc := nextSentenceEnd(rest)
		if loc == nil {
			out = append(out, rest)
			break
		}
		end := loc[1]
		s := strings.TrimSpace(rest[:end])
		if s != "" {
			out = append(out, s)
		}
		rest = strings.TrimSpace(rest[end:])
	}
	return out
}

// nextSentenceEnd finds the first end mark that ends a sentence. A period
// after a lone capital letter is a person's initial ("Odile K. this week?"),
// not the end of a sentence.
func nextSentenceEnd(s string) []int {
	off := 0
	for {
		loc := sentenceEnd.FindStringIndex(s[off:])
		if loc == nil {
			return nil
		}
		start, end := off+loc[0], off+loc[1]
		if !isInitial(s, start) {
			return []int{start, end}
		}
		off = end
	}
}

// isInitial reports whether the mark at i is a single "." right after a lone
// capital letter that starts a word.
func isInitial(s string, i int) bool {
	if i < 1 || i >= len(s) || s[i] != '.' || (i+1 < len(s) && strings.ContainsRune(".!?", rune(s[i+1]))) {
		return false
	}
	r, size := utf8.DecodeLastRuneInString(s[:i])
	if !unicode.IsUpper(r) {
		return false
	}
	before := i - size
	if before == 0 {
		return true
	}
	p, _ := utf8.DecodeLastRuneInString(s[:before])
	return unicode.IsSpace(p)
}

var questionFiller = map[string]bool{
	"should": true, "shall": true, "want": true, "me": true, "can": true, "could": true, "would": true,
	"do": true, "does": true, "please": true, "for": true, "on": true, "in": true, "under": true,
	"with": true, "your": true, "my": true, "now": true, "still": true,
}

// sameQuestion reports whether two questions ask the same thing: their
// content words overlap by at least three quarters of the shorter one, and
// they don't name different things. When each names something the other
// doesn't (Lena vs Priya, BL-2304 vs BL-2291, @sam vs @tobias) they are two
// questions, however alike the wording. A question that only adds detail to
// the other ("Pay BL-2291?" vs "Pay BL-2291 (US$1,240.00)?") is the same one.
func sameQuestion(a, b string) bool {
	if namesDiffer(questionRefs(a), questionRefs(b)) {
		return false
	}
	if objectsDiffer(a, b) {
		return false
	}
	wa, wb := content(a), content(b)
	if len(wa) == 0 || len(wb) == 0 {
		return false
	}
	n := 0
	for w := range wa {
		if wb[w] {
			n++
		}
	}
	short := len(wa)
	if len(wb) < short {
		short = len(wb)
	}
	return float64(n) >= 0.75*float64(short)
}

// objectsDiffer reports whether the two questions are about different
// things: past the leading action word (where a rewording happens: "answer"
// vs "reply"), each names a content word the other doesn't ("the agenda" vs
// "the pre-read"). Numbers are left to the Ref check.
func objectsDiffer(a, b string) bool {
	oa, ob := objects(a), objects(b)
	onlyA, onlyB := false, false
	for w := range oa {
		if !ob[w] {
			onlyA = true
		}
	}
	for w := range ob {
		if !oa[w] {
			onlyB = true
		}
	}
	return onlyA && onlyB
}

// objects is a question's content words after its first one, without numbers.
func objects(s string) map[string]bool {
	out := map[string]bool{}
	first := true
	for _, w := range wordRe.FindAllString(normalize(s), -1) {
		if stopwords[w] || questionFiller[w] {
			continue
		}
		if first {
			first = false
			continue
		}
		if strings.IndexFunc(w, func(r rune) bool { return !unicode.IsDigit(r) }) < 0 {
			continue
		}
		out[strings.TrimSuffix(w, "s")] = true
	}
	return out
}

func content(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range wordRe.FindAllString(normalize(s), -1) {
		if stopwords[w] || questionFiller[w] {
			continue
		}
		out[strings.TrimSuffix(w, "s")] = true
	}
	return out
}

var (
	// codeRe finds ids and codes such as invoice BL-2304 or ticket 4512.
	codeRe = regexp.MustCompile(`\b[A-Za-z]{0,5}-?\d[\d,.]*\b`)
	// nameRe finds a capitalized word; the first word of the sentence is
	// skipped by the caller.
	nameRe = regexp.MustCompile(`\p{Lu}[\p{L}'-]+`)
)

// questionRefs returns the Ref-like tokens of a question, lowercased: the
// V5 Ref values (money, time, flight, booking, @handle), ids and codes,
// numbers, and names (a capitalized word that doesn't start the sentence).
func questionRefs(s string) map[string]bool {
	out := map[string]bool{}
	for _, m := range refsInText(s) {
		out[strings.ToLower(strings.TrimSpace(m.value))] = true
	}
	for _, c := range codeRe.FindAllString(s, -1) {
		out[strings.ToLower(strings.TrimRight(c, ",."))] = true
	}
	first := true
	for _, loc := range wordRe.FindAllStringIndex(s, -1) {
		w := s[loc[0]:loc[1]]
		if first {
			first = false
			continue
		}
		if nameRe.MatchString(w) && nameRe.FindString(w) == w && w != "I" {
			out[strings.ToLower(w)] = true
		}
	}
	// A money amount also yields its bare number; keep one spelling.
	for k := range out {
		if strings.ContainsAny(k, "$€£") {
			delete(out, strings.TrimLeft(k, "usc$€£ "))
		}
	}
	return out
}

// namesDiffer reports whether each side names something the other doesn't.
func namesDiffer(a, b map[string]bool) bool {
	onlyA, onlyB := false, false
	for k := range a {
		if !b[k] {
			onlyA = true
			break
		}
	}
	for k := range b {
		if !a[k] {
			onlyB = true
			break
		}
	}
	return onlyA && onlyB
}
