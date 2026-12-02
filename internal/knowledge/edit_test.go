package knowledge_test

import (
	"errors"
	"github.com/Agent-Field/codeaf/internal/knowledgefixture"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

func editableVault(t *testing.T) *knowledge.Vault {
	t.Helper()
	v := knowledge.Open(t.TempDir())
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(v.Directory(), "knowledge")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	fixture := `{"relations":[],"sources":{"s":{"id":"s","session":"chat","text":"Original generated knowledge","role":"user","ts":"2026-10-25T12:00:00Z"}},"claims":[{"id":"c","scope":"Project","text":"Original generated knowledge","kind":"fact","status":"active","evidence":[{"source":"s","quote":"Original"}]}],"notes":[{"id":"page","kind":"subject","title":"Architecture","scope":"Project","folder":["Project"],"claims":["c"],"sections":[{"heading":"Recorded knowledge","paragraphs":[{"text":"[fact] Original generated knowledge","claims":["c"]}]}],"links":[{"id":"other","kind":"related","reason":"Related reading"}]},{"id":"other","kind":"subject","title":"Other","scope":"Project","folder":["Project"],"claims":[],"sections":[{"heading":"Related","paragraphs":[{"text":"Architecture","claims":[],"evidence":[],"inline_links":[{"start":0,"end":12,"id":"page"}]}]}],"links":[{"id":"page","kind":"mention","reason":"Mentioned"}]}]}`
	if err := knowledgefixture.Write(filepath.Join(filepath.Dir(dir), "knowledge.sqlite"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestHumanKnowledgeEditsSurviveReopenAndKeepProvenanceHonest(t *testing.T) {
	v := editableVault(t)
	page, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	if page.Revision == "" || !strings.Contains(knowledge.PageMarkdown(page), "Original generated knowledge") {
		t.Fatal("page is not editable")
	}
	body := "## Human correction\n\nUse [[other|Other]] for revised architecture."
	if err := v.EditPage(page.ID, page.Revision, body); err != nil {
		t.Fatal(err)
	}
	updated, err := v.Read(page.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.HumanEdited || knowledge.PageMarkdown(updated) != body || updated.Title != page.Title {
		t.Fatalf("manual page lost identity/body: %+v", updated)
	}
	if len(updated.Evidence) != 1 || len(updated.Sections[0].Paragraphs[0].Evidence) != 0 || len(updated.Sections[0].Paragraphs[0].Claims) != 0 {
		t.Fatal("human prose inherited generated evidence")
	}
	hits, err := v.Search("revised architecture", 10)
	if err != nil || len(hits) == 0 || hits[0].Page.ID != "page" {
		t.Fatalf("edited prose not searchable: %v %v", hits, err)
	}
	if err := v.EditPage(page.ID, page.Revision, "stale overwrite"); !errors.Is(err, knowledge.ErrPageChanged) {
		t.Fatalf("stale save accepted: %v", err)
	}
	if err := v.DeletePage(page.ID, page.Revision); !errors.Is(err, knowledge.ErrPageChanged) {
		t.Fatalf("stale delete accepted: %v", err)
	}
}

func TestDeletedKnowledgePageDisappearsFromRecallAndGraph(t *testing.T) {
	v := editableVault(t)
	page, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	if err = v.DeletePage(page.ID, page.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = v.Read(page.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted page still readable: %v", err)
	}
	hits, err := v.Search("Original generated knowledge", 10)
	if err != nil || len(hits) != 0 {
		t.Fatalf("deleted page still searchable: %v %v", hits, err)
	}
	other, err := v.Read("other")
	if err != nil {
		t.Fatal(err)
	}
	if len(other.Links) != 0 || len(other.Sections[0].Paragraphs[0].InlineLinks) != 0 {
		t.Fatal("deleted destination still linked")
	}
	if _, err = os.Stat(filepath.Join(v.Directory(), "knowledge.sqlite")); err != nil {
		t.Fatal("deletion removed original generated evidence")
	}
}

func TestHumanKnowledgeClearsOldLinksAndKeepsCodeExamplesLiteral(t *testing.T) {
	v := editableVault(t)
	page, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	body := "Show `[[other]]` as syntax.\n\n```md\n[[other]]\n```"
	if err = v.EditPage(page.ID, page.Revision, body); err != nil {
		t.Fatal(err)
	}
	updated, err := v.Read(page.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Links) != 0 {
		t.Fatal("manual prose inherited removed generated links")
	}
	for _, section := range updated.Sections {
		for _, para := range section.Paragraphs {
			if len(para.InlineLinks) != 0 {
				t.Fatal("code examples became live graph links")
			}
		}
	}
	other, err := v.Read("other")
	if err != nil {
		t.Fatal(err)
	}
	if len(other.Backlinks) != 0 {
		t.Fatal("removed manual reference left a stale backlink")
	}
}

func TestLibrarySettlementKeepsTheChosenAccountAsAHumanEdit(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	fixture := `{"relations":[],"sources":{"a":{"id":"a","session":"chat-a","role":"user","text":"Use 7443","ts":"2026-10-25T12:00:00Z"},"b":{"id":"b","session":"chat-b","role":"user","text":"Use 8443","ts":"2026-10-26T12:00:00Z"}},"claims":[{"id":"old","text":"Use 7443","kind":"fact","status":"active","evidence":[{"source":"a","quote":"Use 7443"}]},{"id":"new","text":"Use 8443","kind":"fact","status":"active","evidence":[{"source":"b","quote":"Use 8443"}]}],"notes":[{"id":"relay","title":"Relay","kind":"subject","claims":["old","new"],"conflicts":[{"claims":["old","new"],"reason":"Port","state":"unresolved"}],"sections":[{"heading":"Port","paragraphs":[{"text":"Use 7443","claims":["old"]},{"text":"Use 8443","claims":["new"]}]}]}]}`
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := v.ReadDetail("relay")
	if err != nil {
		t.Fatal(err)
	}
	if err = v.SettlePage("relay", page.Revision, page.Conflicts[0].ID, "new", ""); err != nil {
		t.Fatal(err)
	}
	settled, err := v.ReadDetail("relay")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(knowledge.PageMarkdown(settled.Page), "7443") || !strings.Contains(knowledge.PageMarkdown(settled.Page), "8443") || len(settled.Resolutions) != 1 {
		t.Fatal("settlement did not retain the chosen words and replacement history")
	}
	if err = v.SettlePage("relay", page.Revision, page.Conflicts[0].ID, "old", ""); !errors.Is(err, knowledge.ErrPageChanged) {
		t.Fatalf("stale resolution accepted: %v", err)
	}
}

func TestLibraryEditorReceivesCanonicalWikiLinks(t *testing.T) {
	v := editableVault(t)
	page, err := v.ReadDetail("other")
	if err != nil {
		t.Fatal(err)
	}
	if page.EditableMarkdown != "## Related\n\n[[page|Architecture]]" {
		t.Fatalf("editable text lost its wiki reference: %q", page.EditableMarkdown)
	}
}

func TestLibrarySettlementLeavesOtherDisagreementsAvailable(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	raw, err := os.ReadFile("testdata/library-conflict.json")
	if err != nil {
		t.Fatal(err)
	}
	fixture := strings.Replace(string(raw), `"conflicts":[`, `"conflicts":[{"claims":["old","new","third"],"reason":"Another question","state":"unresolved"},`, 1)
	fixture = strings.Replace(fixture, `"claims":[{"id":"old"`, `"claims":[{"id":"third","text":"Another account","kind":"fact","status":"active","evidence":[]},{"id":"old"`, 1)
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := v.ReadDetail("relay")
	if err != nil {
		t.Fatal(err)
	}
	var chosen string
	for _, c := range page.Conflicts {
		if c.Reason == "Port" {
			chosen = c.ID
		}
	}
	if err := v.SettlePage(page.ID, page.Revision, chosen, "new", ""); err != nil {
		t.Fatal(err)
	}
	updated, err := v.ReadDetail(page.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Conflicts) != 1 || updated.Conflicts[0].Reason != "Another question" {
		t.Fatalf("unrelated disagreement lost: %+v", updated.Conflicts)
	}
	if err := v.SettlePage(updated.ID, updated.Revision, updated.Conflicts[0].ID, "third", ""); err != nil {
		t.Fatal(err)
	}
}

func TestLibraryChangesRetainReplacedClaimsAndTheirSource(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	raw, err := os.ReadFile("testdata/library-conflict.json")
	if err != nil {
		t.Fatal(err)
	}
	fixture := strings.Replace(string(raw), `"relations":[]`, `"relations":[{"from":"new","to":"old","kind":"supersedes","reason":"Human correction"}]`, 1)
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := v.ReadDetail("relay")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Changes) != 1 || page.Changes[0].Before != "old" || page.Changes[0].After != "new" || page.Sources["a"].Session != "chat-a" {
		t.Fatal("replacement history or its source was lost")
	}
}

func TestLibraryChoiceRetiresTheOtherAccountAcrossSharedReferences(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	raw, err := os.ReadFile("testdata/library-conflict.json")
	if err != nil {
		t.Fatal(err)
	}
	fixture := strings.Replace(string(raw), `"notes":[`, `"notes":[{"id":"mirror","title":"Earlier notes","claims":["old","new"]},`, 1)
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := v.ReadDetail("relay")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.SettlePage(page.ID, page.Revision, page.Conflicts[0].ID, "old", ""); err != nil {
		t.Fatal(err)
	}
	mirror, err := v.ReadDetail("mirror")
	if err != nil {
		t.Fatal(err)
	}
	for _, claim := range mirror.ClaimDetails {
		if claim.ID == "new" && claim.Status == "active" {
			t.Fatal("the rejected account can still answer recall through an older shared reference")
		}
	}
}

func TestLibraryChoiceHistoryKeepsTheReplacedSourceReachable(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	raw, err := os.ReadFile("testdata/library-conflict.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	page, err := v.ReadDetail("relay")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.SettlePage(page.ID, page.Revision, page.Conflicts[0].ID, "new", ""); err != nil {
		t.Fatal(err)
	}
	page, err = v.ReadDetail("relay")
	if err != nil {
		t.Fatal(err)
	}
	if page.Sources["a"].Session != "chat-a" {
		t.Fatal("the replaced account lost its source chat")
	}
}

func TestLibraryRenameKeepsIdentityAndLearningAndSurvivesBodyEdits(t *testing.T) {
	v := editableVault(t)
	before, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	state, err := v.Status()
	if err != nil {
		t.Fatal(err)
	}
	if err := v.RenamePage(before.ID, before.Revision, "Networking"); err != nil {
		t.Fatal(err)
	}
	renamed, err := knowledge.Open(filepath.Dir(v.Directory())).Read(before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Title != "Networking" || renamed.ID != before.ID || renamed.Scope != before.Scope || renamed.HumanEdited || knowledge.PageMarkdown(renamed) != knowledge.PageMarkdown(before) {
		t.Fatal("renaming changed the guide's identity or learned body")
	}
	after, err := v.Status()
	if err != nil || after.Revision == state.Revision || renamed.Revision == before.Revision {
		t.Fatal("renaming did not publish a new revision")
	}
	if err := v.RenamePage(before.ID, before.Revision, "Stale"); !errors.Is(err, knowledge.ErrPageChanged) {
		t.Fatalf("stale rename: %v", err)
	}
	if err := v.EditPage(renamed.ID, renamed.Revision, "## Human notes\n\nUse [[other|Other]]."); err != nil {
		t.Fatal(err)
	}
	edited, err := v.Read(before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if edited.Title != "Networking" {
		t.Fatal("a body edit erased the title")
	}
	if err := v.RenamePage(edited.ID, edited.Revision, "Connections"); err != nil {
		t.Fatal(err)
	}
	last, err := v.Read(edited.ID)
	if err != nil {
		t.Fatal(err)
	}
	if last.Title != "Connections" || knowledge.PageMarkdown(last) != knowledge.PageMarkdown(edited) {
		t.Fatal("a rename erased the body edit")
	}
}

func TestLibraryCitationPreservesOnlyQuotedMarkdown(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	fixture := `{"relations":[],"sources":{"s":{"id":"message","session":"chat","role":"user","text":"PRIVATE PREFIX\n\n## Pairing\n\nKeep **sharing** explicit.\n\nPRIVATE TAIL"}},"claims":[{"id":"c","scope":"Project","text":"Keep sharing explicit.","kind":"fact","status":"active","evidence":[{"source":"s","quote":"## Pairing Keep **sharing** explicit."}]}],"notes":[{"id":"page","kind":"subject","title":"Pairing","scope":"Project","claims":["c"]}]}`
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := v.ReadDetail("page")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Evidence) != 1 || page.Evidence[0].Quote != "## Pairing\n\nKeep **sharing** explicit." {
		t.Fatal("citation lost its source Markdown")
	}
	if strings.Contains(page.Evidence[0].Quote, "PRIVATE") {
		t.Fatal("citation exposed unquoted source text")
	}
}

func TestLibraryRenamesKeepEarlierWikiLabels(t *testing.T) {
	v := editableVault(t)
	page, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.RenamePage(page.ID, page.Revision, "Networking"); err != nil {
		t.Fatal(err)
	}
	page, err = v.Read(page.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.RenamePage(page.ID, page.Revision, "Connections"); err != nil {
		t.Fatal(err)
	}
	other, err := v.Read("other")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.EditPage(other.ID, other.Revision, "See [[Architecture]] and [[Networking]]."); err != nil {
		t.Fatal(err)
	}
	other, err = v.Read(other.ID)
	if err != nil {
		t.Fatal(err)
	}
	links := other.Sections[0].Paragraphs[0].InlineLinks
	if len(links) != 2 || links[0].ID != page.ID || links[1].ID != page.ID {
		t.Fatal("renaming broke earlier wiki labels")
	}
}

func TestLibraryTitleValidationDoesNotChangeThePage(t *testing.T) {
	v := editableVault(t)
	page, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{" ", "two\nlines", "control\x00character", strings.Repeat("a", 201)} {
		if err := v.RenamePage(page.ID, page.Revision, title); !errors.Is(err, knowledge.ErrInvalidTitle) {
			t.Fatalf("invalid title was accepted: %v", err)
		}
	}
	kept, err := v.Read(page.ID)
	if err != nil || kept.Title != page.Title || kept.Revision != page.Revision {
		t.Fatal("an invalid title changed the page")
	}
	if err := v.RenamePage(page.ID, page.Revision, strings.Repeat("界", 200)); err != nil {
		t.Fatal("valid Unicode title was refused", err)
	}
}

func TestAPageNamesTheOtherPagesLearnedFromTheSameChat(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	fixture := `{"relations":[],"sources":{"a":{"id":"a","session":"chat-a","role":"user","text":"Use 7443","ts":"2026-10-25T12:00:00Z"},"a2":{"id":"a2","session":"chat-a","role":"user","text":"Deploy Friday","ts":"2026-10-25T12:01:00Z"},"b":{"id":"b","session":"chat-b","role":"user","text":"Lunch at noon","ts":"2026-10-26T12:00:00Z"}},"claims":[{"id":"port","text":"Use 7443","kind":"fact","status":"active","evidence":[{"source":"a","quote":"Use 7443"}]},{"id":"deploy","text":"Deploy Friday","kind":"fact","status":"active","evidence":[{"source":"a2","quote":"Deploy Friday"}]},{"id":"lunch","text":"Lunch at noon","kind":"fact","status":"active","evidence":[{"source":"b","quote":"Lunch at noon"}]}],"notes":[{"id":"relay","title":"Relay","kind":"subject","claims":["port"],"sections":[{"heading":"Port","paragraphs":[{"text":"Use 7443","claims":["port"]}]}]},{"id":"release","title":"Release","kind":"subject","claims":["deploy"],"sections":[{"heading":"When","paragraphs":[{"text":"Deploy Friday","claims":["deploy"]}]}]},{"id":"food","title":"Food","kind":"subject","claims":["lunch"],"sections":[{"heading":"Lunch","paragraphs":[{"text":"Lunch at noon","claims":["lunch"]}]}]}]}`
	if err := knowledgefixture.Write(filepath.Join(v.Directory(), "knowledge.sqlite"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := v.ReadDetail("relay")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.AlsoFromChats) != 1 || page.AlsoFromChats[0].ID != "release" {
		t.Fatalf("also from chats: %+v", page.AlsoFromChats)
	}
	lessons := page.AlsoFromChats[0].Lessons
	if len(lessons) != 1 || lessons[0].ID != "deploy" || lessons[0].Text != "Deploy Friday" {
		t.Fatalf("the sibling page should name the lesson the same chat taught it: %+v", lessons)
	}
}
