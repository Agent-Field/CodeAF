package pipeline

import "testing"

// A LIBRARY STEP IS RENAMED AS ITS OWN SAVE: its definition and every library
// pipeline that runs it take the new name, a step no pipeline runs yet is
// renamed too, and the new name is checked as every new step name is.
func TestALibraryStepIsRenamedWhetherOrNotAPipelineRunsIt(t *testing.T) {
	used, err := LibraryEdited("", []EditOp{addPipeline("docs", "write", "proof"), add("docs", "docs-check", "write", "check the docs")})
	if err != nil {
		t.Fatal(err)
	}
	renamed, err := RenameLibraryStep(used.Text, "docs-check", "docs-lint")
	if err != nil {
		t.Fatal(err)
	}
	lib := mustLibrary(t, renamed.Text)
	if joined(lib.Pipeline["docs"]) != "write,docs-lint,proof" {
		t.Fatalf("the pipeline runs %s", joined(lib.Pipeline["docs"]))
	}
	if _, kept := lib.Steps["docs-check"]; kept {
		t.Fatalf("the old definition stayed: %s", renamed.Text)
	}
	if _, moved := lib.Steps["docs-lint"]; !moved {
		t.Fatalf("the definition did not move: %s", renamed.Text)
	}

	// A removed pipeline takes its own steps with it
	// (TestRemovePipelineDropsTheStepsOnlyItUsed), so the step no pipeline
	// runs is written straight into the library's text.
	alone, refused := CheckLibrary("pipeline:\n  docs: [write, proof]\nsteps:\n  docs-check:\n    prompt: check the docs\n")
	if refused != "" {
		t.Fatal(refused)
	}
	if _, defined := mustLibrary(t, string(alone)).Steps["docs-check"]; !defined {
		t.Fatalf("the fixture lost its definition: %s", alone)
	}
	renamed, err = RenameLibraryStep(string(alone), "docs-check", "docs-lint")
	if err != nil {
		t.Fatalf("a step no pipeline runs was not renamed: %v", err)
	}
	if _, moved := mustLibrary(t, renamed.Text).Steps["docs-lint"]; !moved {
		t.Fatalf("the definition did not move: %s", renamed.Text)
	}

	for _, to := range []string{"approve", "X", "a", "docs-check"} {
		if _, err := RenameLibraryStep(used.Text, "docs-check", to); err == nil {
			t.Errorf("a rename to %q was taken", to)
		}
	}
	if _, err := RenameLibraryStep(used.Text, "nothing-here", "something"); err == nil {
		t.Error("a step the library does not have was renamed")
	}
}
