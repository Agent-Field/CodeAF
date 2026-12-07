package sim

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The law: brain code and prompts never name a simulated person, brand,
// sender or fixture. A fix that does is fitted to the corpus, not general.
// The banned list is derived, not typed: the simulator's name pools, the
// public brands it sends from, and every sender in the corpus and the
// hand-written scenarios. It covers internal/afibrain except the simulator
// itself, testdata and tests.
func TestBrainCodeNamesNoSimulatedPersonBrandOrSender(t *testing.T) {
	var names []string
	for _, pool := range [][]string{firstNames, renameFirst, orgWords, renameOrg, pubs, stores} {
		names = append(names, pool...)
	}
	for _, b := range append(append([]brand(nil), airlines...), rideApps...) {
		names = append(names, b.Name)
	}
	for _, f := range append(firstNames, renameFirst...) {
		names = append(names, "@"+strings.ToLower(f))
	}
	names = append(names, fixtureSenders(t)...)
	var alts []string
	seen := map[string]bool{}
	for _, n := range names {
		if n = strings.TrimSpace(n); n == "" || seen[n] {
			continue
		}
		seen[n] = true
		alts = append(alts, regexp.QuoteMeta(n))
	}
	sort.Slice(alts, func(i, j int) bool { return len(alts[i]) > len(alts[j]) })
	banned := regexp.MustCompile(`(?:^|[^\pL\pN@])(` + strings.Join(alts, "|") + `)(?:[^\pL\pN]|$)`)
	root := ".."
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" || p == filepath.Join(root, "sim") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(p)
		if strings.HasSuffix(p, "_test.go") || ext != ".go" && ext != ".md" && ext != ".txt" && ext != ".tmpl" {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if m := banned.FindStringSubmatch(line); m != nil {
				t.Errorf("%s:%d names %q: %s", p, i+1, m[1], strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// fixtureSenders are the display names of every mail sender in the corpus
// and the hand-written scenarios. "me", the owner's own mark, is a token.
func fixtureSenders(t *testing.T) []string {
	t.Helper()
	files, _ := filepath.Glob("testdata/corpus/*.jsonl")
	more, _ := filepath.Glob("../eval/testdata/scenarios/*.jsonl")
	files = append(files, more...)
	if len(files) < 40 {
		t.Fatalf("found %d scenario files, want the corpus and the hand-written scenarios", len(files))
	}
	display := regexp.MustCompile(`^\s*(.*?)\s*<[^>]*>\s*$`)
	var out []string
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			var l struct {
				T      string `json:"t"`
				Signal struct {
					Actors []string `json:"actors"`
				} `json:"signal"`
			}
			if json.Unmarshal(sc.Bytes(), &l) != nil || l.T != "signal" {
				continue
			}
			for _, a := range l.Signal.Actors {
				name := strings.TrimSpace(a)
				if m := display.FindStringSubmatch(a); m != nil {
					name = m[1]
				}
				if name != "" && name != "me" && (!strings.Contains(name, "@") || strings.HasPrefix(name, "@")) {
					out = append(out, name)
				}
			}
		}
		fh.Close()
	}
	return out
}
