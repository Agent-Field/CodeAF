package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
)

// The Library row takes `model:effort` like the planner row. The model chip
// reads the model, the board's "· medium" reads model_effort, and building the
// Library still runs on the bare model id.
func TestLibraryModelRowCarriesARecallEffort(t *testing.T) {
	profile := t.TempDir()
	b := &appBackend{profileDir: profile}
	row := "deepseek/deepseek-v4.1-flash:medium"
	if err := b.applyExtra(appwire.SettingsPatch{KnowledgeModel: &row}, profile); err != nil {
		t.Fatal(err)
	}
	if got := config.KnowledgeModelAt(profile, "chosen/model"); got != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("compilation model %q kept the effort suffix", got)
	}
	if got := config.KnowledgeEffortAt(profile); got != "medium" {
		t.Fatalf("recall effort %q, want medium", got)
	}
	snapshot, err := b.KnowledgeSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Model != "deepseek/deepseek-v4.1-flash" || snapshot.ModelEffort != "medium" {
		t.Fatalf("snapshot model %q effort %q", snapshot.Model, snapshot.ModelEffort)
	}
	bare := "deepseek/deepseek-v4.1-flash"
	if err := b.applyExtra(appwire.SettingsPatch{KnowledgeModel: &bare}, profile); err != nil {
		t.Fatal(err)
	}
	if got := config.KnowledgeEffortAt(profile); got != "" {
		t.Fatalf("a row with no effort reported %q", got)
	}
}
