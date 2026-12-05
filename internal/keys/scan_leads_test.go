package keys

import (
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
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

// A rule's byte search only filters if its literal is one that ordinary text
// does not hold. THE GITHUB-TOKEN RULE SEARCHED FOR THE TWO LETTERS "gh", which
// every word of ordinaryText has, so nearly every chunk of a folder went on to
// the regular expression: 10.3 of the 12 seconds a first scan of a 1.1 GB
// folder took (3.7 seconds with the four-byte prefixes), and a quit waits for
// that scan when the chat's first save is still screening the folder (#3032).
// No secret shape starts with fewer than three bytes, so no rule searches for
// fewer, and the github-token prefixes are the ones pinned against ordinary
// text. The other rules' leads ("sk-", "xox") are in a few ordinary words
// ("task-specific", "xoxo") and cost 0.9 and 0.3 seconds on that folder; a
// word-boundary byte search would trim them and is a change of its own.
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
		}
		if r.hit("", []byte(ordinaryText)) {
			t.Errorf("rule %q flags ordinary text", r.name)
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
