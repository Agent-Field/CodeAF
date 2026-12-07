package serve

import (
	"os"
	"path/filepath"
	"testing"
)

// THE CATALOG SAYS WHAT EACH SKILL DOES AND HOW MANY THERE ARE, so a list and
// a sidebar count need no body read and no paging.
func TestOrganizationSkillCatalogSaysWhatAndHowMany(t *testing.T) {
	o := newWSOrg(t)
	if err := os.WriteFile(filepath.Join(o.st.Root(), "org-skills.json"), []byte(`[
		{"id":"review","name":"Review","owner":"santosh","revision":1,"version":"1.0","skill_md":"---\nname: review\ndescription: Review the patch\n---\nbody"},
		{"id":"triage","name":"Triage","owner":"santosh","revision":1,"version":"1.0","skill_md":"no frontmatter"}
	]`), 0600); err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Total  int
		Skills []struct {
			ID          string
			Description string
		}
	}
	o.do(t, "mia", "GET", "/v1/skills", -1, nil, 200, &catalog)
	if catalog.Total != 2 || len(catalog.Skills) != 2 || catalog.Skills[0].Description != "Review the patch" || catalog.Skills[1].Description != "" {
		t.Fatalf("catalog: %+v", catalog)
	}
}
