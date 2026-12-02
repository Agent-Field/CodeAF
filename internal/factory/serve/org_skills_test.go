package serve

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestOrganizationSkillCatalogListsProvisionedSkillsWithoutBodies(t *testing.T) {
	o := newWSOrg(t)
	if err := os.WriteFile(filepath.Join(o.st.Root(), "org-skills.json"), []byte(`[
		{"id":"review","name":"Review","owner":"santosh","revision":2,"version":"1.0","skill_md":"Review the patch.","supporting_files":{"references/checklist.md":"Check tests."}}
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
		Body            string            `json:"skill_md"`
		Files           []string          `json:"files"`
		SupportingFiles map[string]string `json:"supporting_files"`
	}
	o.do(t, "mia", "GET", "/v1/skills/review?revision=2", -1, nil, 200, &skill)
	if skill.Body != "Review the patch." || len(skill.Files) != 1 || skill.Files[0] != "references/checklist.md" || skill.SupportingFiles[skill.Files[0]] != "Check tests." {
		t.Fatalf("skill contents: %+v", skill)
	}
	o.do(t, "mia", "GET", "/v1/skills/review?revision=1", -1, nil, 409, nil)
	o.do(t, "mia", "GET", "/v1/skills/missing?revision=1", -1, nil, 404, nil)
}

func TestOrganizationSkillScopeRequiresOperatorAndCurrentRevision(t *testing.T) {
	o := newWSOrg(t)
	if err := os.WriteFile(filepath.Join(o.st.Root(), "org-skills.json"), []byte(`[
		{"id":"review","name":"Review","owner":"santosh","revision":2,"version":"1.0","skill_md":"Review the patch."}
	]`), 0600); err != nil {
		t.Fatal(err)
	}
	const route = "/v1/skills/review/scope"
	on := map[string]any{"new_chats": true, "roles": []string{}, "scripts": "disabled"}
	o.do(t, "mia", "PUT", route, 0, on, 403, nil)
	o.do(t, "owner", "PUT", route, -1, on, 428, nil)
	o.do(t, "owner", "PUT", route, 0, on, 200, nil)
	o.do(t, "owner", "PUT", route, 0, on, 409, nil)
	var result struct {
		Scope struct {
			Revision int
			NewChats bool `json:"new_chats"`
		}
		On int
	}
	o.do(t, "mia", "GET", "/v1/skills/review?revision=2", -1, nil, 200, &result)
	if result.Scope.Revision != 1 || !result.Scope.NewChats || result.On != 1 {
		t.Fatalf("skill scope: %+v", result)
	}
}

func TestOrganizationSkillUsageIsVisibleOnlyToTheChatOwner(t *testing.T) {
	o := newWSOrg(t)
	if err := os.WriteFile(filepath.Join(o.st.Root(), "org-skills.json"), []byte(`[
		{"id":"review","name":"Review","owner":"santosh","revision":2,"version":"1.0","skill_md":"Review the patch."}
	]`), 0600); err != nil {
		t.Fatal(err)
	}
	o.serverMode(t, func(_ context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turn.Step(api.AgentEntryAgent, "Reviewed.", "", false)
		return AgentTurnEnd{}, nil
	})
	ws := contractSpace(t, o, "santosh")
	before := contractChat(t, o, ws, "")
	o.do(t, "owner", "PUT", "/v1/skills/review/scope", 0,
		map[string]any{"new_chats": true, "roles": []string{}, "scripts": "disabled"}, 200, nil)
	after := contractChat(t, o, ws, "")
	for _, chat := range []string{before.ID, after.ID} {
		o.do(t, "santosh", "POST", "/v1/workstreams/"+ws+"/agent/messages", -1,
			api.AgentMessageNew{Chat: chat, Text: "Review this."}, 202, nil)
		o.settle()
	}
	var result struct{ Uses []struct{ Chat string } }
	const path = "/v1/skills/review/usage?revision=2"
	o.do(t, "santosh", "GET", path, -1, nil, 200, &result)
	if len(result.Uses) != 1 || result.Uses[0].Chat != after.ID {
		t.Fatalf("skill usage: %+v", result)
	}
	o.do(t, "mia", "GET", path, -1, nil, 200, &result)
	if len(result.Uses) != 0 {
		t.Fatalf("another member's usage: %+v", result)
	}
}

// L08: each catalog row says what the skill does and how often the caller's
// own chats ran the listed revision; another member's uses are not counted.
func TestOrganizationSkillCatalogSaysWhatEachDoesAndTheCallersUses(t *testing.T) {
	o := newWSOrg(t)
	if err := os.WriteFile(filepath.Join(o.st.Root(), "org-skills.json"), []byte(`[
		{"id":"review","name":"Review","owner":"santosh","revision":2,"version":"1.0","skill_md":"---\nname: review\ndescription: Review a patch for tests and risk\n---\nReview the patch."}
	]`), 0600); err != nil {
		t.Fatal(err)
	}
	for i, who := range []string{"mia", "mia", "abir"} {
		use := factory.OrgSkillUse{Turn: "t" + string(rune('a'+i)), Chat: "c", Workstream: "ws", At: "2026-12-01T00:00:00Z", Skills: map[string]int{"review": 2}}
		if err := o.st.AddOrgSkillUse(who, use); err != nil {
			t.Fatal(err)
		}
	}
	var catalog api.OrgSkillCatalog
	o.do(t, "mia", "GET", "/v1/skills", -1, nil, 200, &catalog)
	if len(catalog.Skills) != 1 || catalog.Skills[0].Description != "Review a patch for tests and risk" || catalog.Skills[0].Uses != 2 {
		t.Fatalf("catalog: %+v", catalog.Skills)
	}
}
