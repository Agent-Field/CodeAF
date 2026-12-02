package appwire

import "testing"

func TestLibraryStepsSayEachStepsRoleAndWhereItCameFrom(t *testing.T) {
	text := "pipeline:\n  triage: [reproduce, proof]\nsteps:\n  reproduce:\n    prompt: reproduce it first\n    effort: cheap\n"
	steps := LibrarySteps(text, []FactoryLibraryChoice{{Name: "triage", From: "library", Steps: []string{"reproduce", "proof"}}})
	if len(steps) != 2 {
		t.Fatalf("steps = %+v, want reproduce and proof", steps)
	}
	got := map[string]FactoryLibraryStep{}
	for _, s := range steps {
		got[s.Name] = s
	}
	if r := got["reproduce"]; r.From != "library" || r.Kind != "chat" || r.Effort != "cheap" || len(r.Pipelines) != 1 || r.Pipelines[0] != "triage" {
		t.Fatalf("reproduce = %+v, want a library chat step on cheap effort used by triage", r)
	}
	if p := got["proof"]; p.From != "built_in" {
		t.Fatalf("proof = %+v, want the shipped step", p)
	}
	if LibrarySteps("", nil) != nil {
		t.Fatal("an empty library names no steps")
	}
}

func TestLibraryStepsCarryTheModelTheLibraryPinsAStepTo(t *testing.T) {
	text := "pipeline:\n  triage: [reproduce, proof]\nsteps:\n  reproduce:\n    prompt: reproduce it first\n    model: deepseek/deepseek-v4.1-flash\n"
	steps := LibrarySteps(text, []FactoryLibraryChoice{{Name: "triage", From: "library", Steps: []string{"reproduce", "proof"}}})
	got := map[string]FactoryLibraryStep{}
	for _, s := range steps {
		got[s.Name] = s
	}
	if r := got["reproduce"]; r.Model != "deepseek/deepseek-v4.1-flash" || r.From != "library" {
		t.Fatalf("reproduce = %+v, want the pinned model from the library", r)
	}
	if p := got["proof"]; p.Model != "" {
		t.Fatalf("proof = %+v, want no model: the shipped step pins none", p)
	}
}
