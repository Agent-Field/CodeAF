package pipeline

// ── PIPELINE STARTERS ───────────────────────────────────────────────────────
//
// A starter is a pipeline codeaf suggests for a factory's library: a name and
// the shipped steps it runs, in order. Nothing runs a starter as it stands;
// the desk offers it, and the operator adds it to the library with an
// add_pipeline edit (factory.library_preview, then factory.library_set). Each
// starter uses only shipped steps, so it adds no step definitions, and none
// takes a reserved name (issue, pr, ci). The built-in issue pipeline is the
// one every factory already runs and is not a starter.

// Starter is one suggested pipeline.
type Starter struct {
	Name  string   `json:"name"`
	Title string   `json:"title"`
	About string   `json:"about"`
	Steps []string `json:"steps"`
}

// Starters is every pipeline codeaf suggests, each a fresh copy.
func Starters() []Starter {
	return []Starter{
		{Name: "bugfix", Title: "Bug fix", About: "Plan the fix, write it, run the tests, review it and prove the bug is gone.",
			Steps: []string{"plan", "write", "test", "review", "proof"}},
		{Name: "feature", Title: "Feature", About: "Plan the feature, write it, test it, review it and its security, and prove it works.",
			Steps: []string{"plan", "write", "test", "review", "security", "proof"}},
		{Name: "docs-update", Title: "Docs update", About: "Write the change to the docs, review it and prove it says what was asked.",
			Steps: []string{"write", "review", "proof"}},
	}
}
