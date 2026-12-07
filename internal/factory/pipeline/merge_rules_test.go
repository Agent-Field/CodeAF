package pipeline

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// NAMED MERGE RULES ARE A FILE KEY under merge: read, written back, pinned
// with the recipe's merge policy, refused when malformed, kept from a
// personal file, and a key an older reader would drop.
func TestAFileNamesItsMergeRules(t *testing.T) {
	const text = `merge:
  auto: on
  rules:
    - name: small and green
      max_size: S
    - name: docs merge by itself
      paths: [docs/, README.md]
`
	f, err := Parse(text)
	if err != nil || len(f.Problems) > 0 {
		t.Fatalf("%v %v", err, f.Problems)
	}
	want := []factory.MergeRule{{Name: "small and green", MaxSize: "s"}, {Name: "docs merge by itself", Paths: []string{"docs/", "README.md"}}}
	got := f.Recipe().Merge.Rules
	if len(got) != 2 || got[0].Name != want[0].Name || got[0].MaxSize != "s" || got[1].Name != want[1].Name || strings.Join(got[1].Paths, ",") != "docs/,README.md" {
		t.Fatalf("rules = %+v", got)
	}
	data, err := Encode(f)
	if err != nil || !strings.Contains(string(data), "rules:") {
		t.Fatalf("%v\n%s", err, data)
	}
	if back, _ := Parse(string(data)); len(back.Merge.Rules) != 2 || back.Merge.Rules[1].Paths[0] != "docs/" {
		t.Fatalf("round trip: %+v", back.Merge)
	}
	if !RuntimeKeysIn(text) {
		t.Fatal("merge.rules is a key an older reader would drop")
	}
	for name, bad := range map[string]string{
		"no name":        "merge:\n  rules:\n    - max_size: s\n",
		"a bad size":     "merge:\n  rules:\n    - name: x\n      max_size: tiny\n",
		"a dotdot path":  "merge:\n  rules:\n    - name: x\n      paths: [../x]\n",
		"a twice name":   "merge:\n  rules:\n    - name: x\n    - name: X\n",
		"an unknown key": "merge:\n  rules:\n    - name: x\n      green: yes\n",
	} {
		if g, _ := Parse(bad); len(g.Problems) == 0 {
			t.Errorf("%s: no problem", name)
		}
	}
}
