package knowledge

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/config"
)

// ONE MODEL BUILDS THE LIBRARY TOO (integrator review of live round 6). A
// session launched on one model compiled its Library on the knowledge row a
// person once saved, so a pinned run still called a second model. A vault
// told the pin compiles on it, whatever the row says; one told only the
// person's model still lets the row override it.
func TestAPinnedVaultCompilesOnThePinOverTheKnowledgeRow(t *testing.T) {
	profile := t.TempDir()
	if err := os.WriteFile(filepath.Join(profile, "config.json"), []byte(`{"`+config.KeyKnowledgeModel+`":"other/row-model"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	pinned, err := Open(profile).WithPinnedModel(func() string { return "deepseek/deepseek-v4.1-flash" }).Status()
	if err != nil {
		t.Fatal(err)
	}
	if pinned.Model != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("a pinned vault compiles on %q; want the pin", pinned.Model)
	}
	chosen, err := Open(profile).WithChosenModel(func() string { return "deepseek/deepseek-v4.1-flash" }).Status()
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Model != "other/row-model" {
		t.Fatalf("an unpinned vault compiles on %q; want the person's row", chosen.Model)
	}
}
