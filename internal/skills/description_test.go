package skills

import "testing"

// A catalog row says what the skill says about itself, and nothing for a
// SKILL.md that gives no description.
func TestDescriptionReadsTheFrontmatter(t *testing.T) {
	if got := Description("---\nname: redact\ndescription: Redact PDFs: forms and footers\n---\nbody\n"); got != "Redact PDFs: forms and footers" {
		t.Fatalf("description = %q", got)
	}
	if got := Description("no frontmatter"); got != "" {
		t.Fatalf("made up a description: %q", got)
	}
}
