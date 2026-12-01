package serve

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOrganizationSkillCatalogListsProvisionedSkillsWithoutBodies(t *testing.T) {
	o := newWSOrg(t)
	if err := os.WriteFile(filepath.Join(o.st.Root(), "org-skills.json"), []byte(`[
		{"id":"review","name":"Review","owner":"santosh","revision":2,"version":"1.0","skill_md":"Review the patch."}
	]`), 0600); err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Skills []struct {
			ID       string
			Revision int
			Body     string `json:"skill_md"`
		}
	}
	o.do(t, "mia", "GET", "/v1/skills", -1, nil, 200, &catalog)
	if len(catalog.Skills) != 1 || catalog.Skills[0].ID != "review" || catalog.Skills[0].Revision != 2 || catalog.Skills[0].Body != "" {
		t.Fatalf("catalog: %+v", catalog)
	}
	var skill struct {
		Body string `json:"skill_md"`
	}
	o.do(t, "mia", "GET", "/v1/skills/review?revision=2", -1, nil, 200, &skill)
	if skill.Body != "Review the patch." {
		t.Fatalf("skill body: %q", skill.Body)
	}
	o.do(t, "mia", "GET", "/v1/skills/review?revision=1", -1, nil, 409, nil)
	o.do(t, "mia", "GET", "/v1/skills/missing?revision=1", -1, nil, 404, nil)
}
