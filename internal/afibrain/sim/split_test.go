package sim_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

// split.json holds out about a quarter of the corpus, chosen before any fix,
// so a fix is judged on scenarios the loop never looked at.
func TestTheHeldOutSplitPartitionsTheCorpus(t *testing.T) {
	raw, err := os.ReadFile("testdata/split.json")
	if err != nil {
		t.Fatal(err)
	}
	var split struct {
		Rule    string   `json:"rule"`
		HeldOut []string `json:"heldout"`
	}
	if err := json.Unmarshal(raw, &split); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(split.Rule) == "" {
		t.Fatal("split.json says no rule for its choice")
	}
	corpus := map[string]bool{}
	for _, f := range sim.Corpus() {
		corpus[strings.TrimSuffix(f.Name, ".jsonl")] = true
	}
	seen := map[string]bool{}
	for _, n := range split.HeldOut {
		if !corpus[n] {
			t.Errorf("held-out %q is not in the corpus", n)
		}
		if seen[n] {
			t.Errorf("held-out %q is listed twice", n)
		}
		seen[n] = true
	}
	if share := float64(len(seen)) / float64(len(corpus)); share < 0.2 || share > 0.3 {
		t.Errorf("held out %d of %d (%.0f%%), want about 25%%", len(seen), len(corpus), share*100)
	}
}
