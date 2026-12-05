package keys

import (
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// ordinaryText is what nearly every folder is made of: prose and source. Each
// of its words is one a scan meets thousands of times, and none is a secret.
const ordinaryText = `The night was bright and the light was high above the right bank, and although
it rained through the weight of the evening nobody thought it enough to laugh at.
He bought eight ladders, taught his daughter to climb them, and brought her home.
func (s *Server) serve(ctx context.Context, high, right int) error {
	// Walk through every neighbour, enough that the weight of each is known.
	return s.through(ctx, high+right)
}
`

// lookalikeText is ordinary text that holds, inside plain words, the literals
// the "sk-", "xox" and "AKIA" rules used to search for: "sk-" in "task-specific"
// and "risk-free", "xox" in "xoxo" (a way of signing a letter), "AKIA" in
// "MAKIAS". None of it is a secret, and none of it may reach an expression.
const lookalikeText = `The task-specific risk-free disk-based flask-driven jobs ran.
Love, xoxo. It was a MAKIAS of OAKIAN and a lowercase xoxbad, as in desk-bound tasks.
`

// A rule's byte search only filters if what it searches for is something that
// ordinary text does not hold. THE GITHUB-TOKEN RULE SEARCHED FOR THE TWO
// LETTERS "gh", which every word of ordinaryText has, so nearly every chunk of
// a folder went on to the regular expression: 10.3 of the 12 seconds a first
// scan of a 1.1 GB folder took (3.7 seconds with the four-byte prefixes), and a
// quit waits for that scan when the chat's first save is still screening the
// folder (#3032). No secret shape starts with fewer than three bytes, so no
// rule searches for fewer. The "sk-" rule's lead is in ordinary words
// ("task-specific") and is therefore searched for at a word boundary only, and
// the slack rule's leads are "xoxb-" and "xoxp-", not "xox" ("xoxo"). Neither
// text may reach ANY rule's expression.
func TestContentRuleLeadsAreNotInOrdinaryText(t *testing.T) {
	for _, r := range contentRules {
		if len(r.leads) == 0 {
			t.Errorf("rule %q has no lead, so every chunk runs its expression", r.name)
		}
		for _, lead := range r.leads {
			if len(lead) < 3 {
				t.Errorf("rule %q lead %q is shorter than three bytes", r.name, lead)
			}
			if r.name == "github-token" && strings.Contains(ordinaryText, lead) {
				t.Errorf("rule %q lead %q is in ordinary text, so the byte search filters nothing", r.name, lead)
			}
			if r.name == "slack-token" && strings.Contains(lookalikeText, lead) {
				t.Errorf("rule %q lead %q is in ordinary words, so the byte search filters nothing", r.name, lead)
			}
		}
		for name, text := range map[string]string{"ordinary text": ordinaryText, "lookalikes": lookalikeText, "both, many times": strings.Repeat(ordinaryText+lookalikeText, 800)} {
			if r.reaches([]byte(text)) {
				t.Errorf("rule %q runs its expression on %s", r.name, name)
			}
			if r.hit("", []byte(text)) {
				t.Errorf("rule %q flags %s", r.name, name)
			}
		}
	}
}

// Every GitHub token prefix is still caught, a lookalike is still not, and a
// file full of "gh" is clean.
func TestGithubTokenFindingsAreUnchanged(t *testing.T) {
	long := strings.Repeat("a", 36)
	cases := []struct {
		body, rule string // rule "" = clean
	}{
		{"ghp_" + long, "github-token"},
		{"gho_" + long, "github-token"},
		{"ghu_" + long, "github-token"},
		{"ghs_" + long, "github-token"},
		{"ghr_" + long, "github-token"},
		{"token=ghp_" + strings.Repeat("B9", 15), "github-token"},
		{strings.Repeat("x", 70000) + " ghs_" + long, "github-token"},
		{"ghx_" + long, ""},
		{"ghp_" + strings.Repeat("a", 29), ""},
		{"xghp_" + long, ""},
		{"gh_" + long, ""},
		{strings.Repeat(ordinaryText, 40), ""},
	}
	root := t.TempDir()
	for i, c := range cases {
		name := filepath.Join(root, "f"+string(rune('a'+i))+".txt")
		if err := os.WriteFile(name, []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]string{}
	for _, f := range ScanTree(root) {
		got[f.Path] = f.Rule
	}
	for i, c := range cases {
		name := "f" + string(rune('a'+i)) + ".txt"
		if got[name] != c.rule {
			t.Errorf("case %d: rule %q, want %q", i, got[name], c.rule)
		}
	}
}

// A rule's byte search may only ever skip work, never change the answer: on
// chunks built from the fragments that matter, it must agree with the bare
// expression.
func TestContentRuleLeadsNeverChangeTheAnswer(t *testing.T) {
	fragments := []string{
		"gh", "ghp", "ghp_", "gho_", "ghu_", "ghs_", "ghr_", "ghx_", "sk-", "xox", "xoxb-", "xoxp-", "AKIA", "-----BEGIN ",
		"RSA PRIVATE KEY-----", "PRIVATE KEY-----", "PuTTY-User-Key-File-", "PuTTY-User-Key-File-3:", "\n", " ", "_", "-",
		"high", "right", "through", "task-", "0123456789", "abcdefghijklmnopqrstuvwxyz", "ABCDEFGHIJKLMNOPQRST", "ABCDEFGHIJKLMNOP", "ABCDEFGH",
		strings.Repeat("a", 29), strings.Repeat("a", 30), strings.Repeat("a", 36),
		"task-specific", "risk-free", "xoxo", "xoxb", "Ask-", "_sk-", "9sk-", "(sk-", "\xc3\xa9", "\xff", "\xc3",
	}
	rng := rand.New(rand.NewSource(3032))
	for _, r := range contentRules {
		reference := regexp.MustCompile(r.pattern)
		hits := 0
		for i := 0; i < 4000; i++ {
			var chunk strings.Builder
			for n := rng.Intn(8) + 1; n > 0; n-- {
				chunk.WriteString(fragments[rng.Intn(len(fragments))])
			}
			content := []byte(chunk.String())
			want := reference.Match(content)
			if got := r.hit("", content); got != want {
				t.Fatalf("rule %q on %q: %v, the bare expression says %v", r.name, content, got, want)
			}
			if want {
				hits++
			}
		}
		if hits == 0 {
			t.Errorf("rule %q: no generated chunk matched, so the comparison proved nothing", r.name)
		}
	}
}

// legacyContentRules are the six expressions, with the literals each searched
// for, as they stood before the word-boundary byte search. They are written out
// here, not read back from contentRules, so that editing a rule's expression or
// lead is a deliberate edit to this table as well: what these tests prove is
// that the new search answers exactly as the old one did.
var legacyContentRules = []struct {
	name, pattern string
	leads         []string
}{
	{"api-key-sk", `\bsk-[A-Za-z0-9_-]{16,}`, []string{"sk-"}},
	{"github-token", `\bgh[pousr]_[A-Za-z0-9]{30,}`, []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_"}},
	{"slack-token", `\bxox[bp]-[A-Za-z0-9-]{10,}`, []string{"xox"}},
	{"aws-access-key", `\bAKIA[0-9A-Z]{16}\b`, []string{"AKIA"}},
	{"private-key-file", `-----BEGIN [A-Z ]*PRIVATE KEY-----`, []string{"-----BEGIN"}},
	{"private-key-file", `(?m)^PuTTY-User-Key-File-[23]:`, []string{"PuTTY-User-Key-File-"}},
}

var legacyExpressions = func() []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, l := range legacyContentRules {
		out = append(out, regexp.MustCompile(l.pattern))
	}
	return out
}()

// legacyHit is what the rule at index i answered before: a plain byte search
// for any of its literals anywhere, then its expression.
func legacyHit(i int, content []byte) bool {
	for _, lead := range legacyContentRules[i].leads {
		if bytes.Contains(content, []byte(lead)) {
			return legacyExpressions[i].Match(content)
		}
	}
	return false
}

// A rule keeps its name and its expression, so the comparison below is against
// the rule set that shipped, and an edit to either has to say so here.
func TestContentRulesKeepTheirNamesAndExpressions(t *testing.T) {
	if len(contentRules) != len(legacyContentRules) {
		t.Fatalf("%d content rules, the table below has %d", len(contentRules), len(legacyContentRules))
	}
	for i, r := range contentRules {
		if r.name != legacyContentRules[i].name || r.pattern != legacyContentRules[i].pattern {
			t.Errorf("rule %d is %q %q, was %q %q", i, r.name, r.pattern, legacyContentRules[i].name, legacyContentRules[i].pattern)
		}
	}
}

// shapedKeys are keys in the shape each rule exists to find, and near misses of
// each, built at run time so that no secret-shaped literal sits in this source.
// The index is the rule's.
func shapedKeys() [][]string {
	rep := func(s string, n int) string { return strings.Repeat(s, n) }
	return [][]string{
		{"sk-" + rep("aB3_-", 6), "sk-proj-" + rep("Zz09", 12), "sk-" + rep("a", 16), "sk-" + rep("a", 15), "sk-" + rep("a", 40) + " "},
		{"ghp_" + rep("a", 36), "gho_" + rep("B9", 15), "ghu_" + rep("a", 30), "ghs_" + rep("a", 29), "ghr_" + rep("a", 40), "ghx_" + rep("a", 36)},
		{"xoxb-1234567890-abcdef", "xoxp-" + rep("9", 10), "xoxb-" + rep("a", 9), "xoxo-1234567890-abcdef", "xoxa-1234567890-abcdef"},
		{"AKIA" + rep("ABCDEFGHIJKLMNOP", 1), "AKIA" + rep("0A", 8), "AKIA" + rep("A", 15), "AKIA" + rep("A", 16) + "z", "AKIA" + rep("A", 17), "akia" + rep("A", 16)},
		{"-----BEGIN RSA PRIVATE KEY-----", "-----BEGIN PRIVATE KEY-----", "-----BEGIN OPENSSH PRIVATE KEY-----", "-----BEGIN CERTIFICATE-----", "-----BEGIN (not a key)"},
		{"PuTTY-User-Key-File-2: ssh-rsa", "PuTTY-User-Key-File-3: ssh-ed25519", "PuTTY-User-Key-File-1: ssh-rsa", "x PuTTY-User-Key-File-2: ssh-rsa"},
	}
}

// Every byte there is, in front of each key shape and each near miss, in
// several settings: the new search answers as the old one did. This is the
// proof that a word boundary is Go's own (ASCII letters, digits and underscore,
// and nothing else: not a UTF-8 byte, not a byte that is no UTF-8).
func TestEveryByteBeforeAKeyAgreesWithTheOldSearch(t *testing.T) {
	pres := []string{"", "zz", "\xc3\xa9"}
	posts := []string{"", "Z", "-"}
	keys := shapedKeys()
	hits := make([]int, len(contentRules))
	for i, r := range contentRules {
		for _, ks := range keys {
			for _, k := range ks {
				for _, pre := range pres {
					for b := 0; b < 256; b++ {
						for _, post := range posts {
							content := []byte(pre + string([]byte{byte(b)}) + k + post)
							want := legacyHit(i, content)
							if got := r.hit("", content); got != want {
								t.Fatalf("rule %q on %q: %v, the old search says %v", r.name, content, got, want)
							}
							if want {
								hits[i]++
							}
						}
					}
				}
			}
		}
		if hits[i] == 0 {
			t.Errorf("rule %q: no generated content matched, so the comparison proved nothing", r.name)
		}
	}
}

// Content built around every lead (and the old, shorter literals), with noise
// of every kind on either side and a body of random length from the bytes keys
// are made of and the bytes they are not: the two searches never part.
func TestRandomKeyShapesAgreeWithTheOldSearch(t *testing.T) {
	noise := []string{"a", "Z", "7", "_", " ", "\n", "\t", "-", "=", "\"", "(", ":", ",", "/", "\xc3\xa9", "\xe2\x82", "\xff", "\x00", "task", "xo", "gh", "sk", "ASK", "BEGIN "}
	body := []string{"a", "Q", "5", "_", "-", " ", "\n", ".", "\xc3\xa9", "=", "+"}
	rng := rand.New(rand.NewSource(12))
	pick := func(from []string, max int) string {
		var b strings.Builder
		for n := rng.Intn(max + 1); n > 0; n-- {
			b.WriteString(from[rng.Intn(len(from))])
		}
		return b.String()
	}
	hit, missed := make([]int, len(contentRules)), make([]int, len(contentRules))
	for i, r := range contentRules {
		leads := append(append([]string{}, legacyContentRules[i].leads...), r.leads...)
		for n := 0; n < 30000; n++ {
			lead := leads[rng.Intn(len(leads))]
			if rng.Intn(4) == 0 && len(lead) > 1 {
				lead = lead[:len(lead)-1] + "?"
			}
			core := lead + strings.Repeat("a", rng.Intn(34)) + pick(body, 40)
			if i == 3 {
				core = lead + strings.Repeat("A", rng.Intn(20)) + pick(body, 3)
			}
			if i == 4 {
				core = lead + " " + strings.Repeat("A", rng.Intn(3)) + " PRIVATE KEY-----" + pick(body, 3)
			}
			if i == 5 {
				core = lead + string("23x"[rng.Intn(3)]) + ":" + pick(body, 5)
			}
			content := []byte(pick(noise, 6) + core + pick(noise, 6))
			want := legacyHit(i, content)
			if got := r.hit("", content); got != want {
				t.Fatalf("rule %q on %q: %v, the old search says %v", r.name, content, got, want)
			}
			if want {
				hit[i]++
			} else {
				missed[i]++
			}
		}
		if hit[i] == 0 || missed[i] == 0 {
			t.Errorf("rule %q: %d generated contents matched and %d did not, so the comparison proved too little", r.name, hit[i], missed[i])
		}
	}
}

// The same answers through a whole scan, by file, with the rule each file is
// flagged under: the lookalikes are clean and the keys are not, wherever a key
// sits in its line and in its file.
func TestAScanFlagsKeysAndNotTheWordsThatHoldTheirLeads(t *testing.T) {
	key := strings.Repeat("aB3_", 6)
	slack := "1234567890-abcdef"
	cases := []struct{ body, rule string }{
		{"the task-specific, risk-free, disk-based jobs; love, xoxo; MAKIAS of OAKIAN\n", ""},
		{strings.Repeat(ordinaryText+lookalikeText, 400), ""},
		{"Ask-" + key, ""},
		{"task-" + key, ""},
		{"_sk-" + key, ""},
		{"9sk-" + key, ""},
		{"sk-" + key[:15], ""},
		{"axoxb-" + slack, ""},
		{"xoxo-" + slack, ""},
		{"xoxb-short", ""},
		{"xAKIAABCDEFGHIJKLMNOP", ""},
		{"sk-" + key, "api-key-sk"},
		{"line one\nsk-" + key + "\n", "api-key-sk"},
		{"key=sk-" + key, "api-key-sk"},
		{`"sk-` + key + `"`, "api-key-sk"},
		{"(sk-" + key + ")", "api-key-sk"},
		{"QUJDREVGR0hJSktMTU5PUA-sk-" + key, "api-key-sk"},
		{"caf\xc3\xa9sk-" + key, "api-key-sk"},
		{"\xffsk-" + key, "api-key-sk"},
		{"task-specific then sk-" + key, "api-key-sk"},
		{strings.Repeat("x", 65536-6) + " sk-" + key, "api-key-sk"},
		// THE EDGE OF A READ IS A BOUNDARY, in the old search as in the new: the scan
		// tests each 64 KiB buffer on its own, and the second one begins at the 128
		// bytes it keeps from the first, so a lead that sits exactly there has no
		// byte before it. The word before "sk-" is no word to that buffer, and the
		// file is flagged although the whole file has "asksk-" there. Kept as it is;
		// moving the overlap is a decision for its own change.
		{strings.Repeat("a", scanReadSize-scanOverlap) + "sk-" + key + strings.Repeat(" ", 200), "api-key-sk"},
		{strings.Repeat("a", scanReadSize-scanOverlap-1) + " sk-" + key + strings.Repeat(" ", 200), "api-key-sk"},
		{strings.Repeat("a", scanReadSize-scanOverlap+1) + "sk-" + key + strings.Repeat(" ", 200), ""},
		{"xoxb-" + slack, "slack-token"},
		{"token: xoxp-" + slack, "slack-token"},
		{"xoxo, then xoxb-" + slack, "slack-token"},
		{"AKIAABCDEFGHIJKLMNOP", "aws-access-key"},
		{"id = AKIAABCDEFGHIJKLMNOP;", "aws-access-key"},
		{"-----BEGIN RSA PRIVATE KEY-----", "private-key-file"},
		{"PuTTY-User-Key-File-2: ssh-rsa", "private-key-file"},
	}
	root := t.TempDir()
	for i, c := range cases {
		if err := os.WriteFile(filepath.Join(root, "f"+strconv.Itoa(i)+".txt"), []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]string{}
	for _, f := range ScanTree(root) {
		got[f.Path] = f.Rule
	}
	for i, c := range cases {
		if rule := got["f"+strconv.Itoa(i)+".txt"]; rule != c.rule {
			t.Errorf("case %d (%.60q): rule %q, want %q", i, c.body, rule, c.rule)
		}
	}
}

// A chunk of text and source that holds the lookalikes costs a byte search and
// nothing more. Before the boundary search every chunk that held "task-" or
// "xoxo" also paid for the "sk-" and "xox" expressions.
func BenchmarkContentRulesOnLookalikeText(b *testing.B) {
	text := []byte(ordinaryText + lookalikeText)
	chunk := bytes.Repeat(text, scanReadSize/len(text)+1)[:scanReadSize]
	b.SetBytes(int64(len(chunk)))
	for b.Loop() {
		for _, r := range contentRules {
			if r.hit("", chunk) {
				b.Fatalf("rule %q flags ordinary text", r.name)
			}
		}
	}
}
