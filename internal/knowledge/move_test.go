package knowledge_test

import (
	"errors"
	"os"
	"testing"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

// A published page moved to another collection is the same page: its id, its
// words and its published state stay, and it is listed once, where it now lives.
func TestMovingAPublishedPageKeepsItsIdentityBodyAndPublishedState(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	from, err := v.CreateCollection("Proof 3")
	if err != nil {
		t.Fatal(err)
	}
	to, err := v.CreateCollection("Ledger notes")
	if err != nil {
		t.Fatal(err)
	}
	body := "## Checks\n\nThe ledger closes on Friday."
	draft, err := v.CreatePage(knowledge.PageCreate{Collection: from.ID, Title: "Proof 3 notes", Markdown: body, Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	published, err := v.PublishPage(draft.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := v.MovePage(published.ID, published.Revision, to.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved.ID != published.ID {
		t.Fatalf("the move made another page: %q then %q", published.ID, moved.ID)
	}
	if moved.Draft {
		t.Fatal("the move lost the published state")
	}
	if got := knowledge.PageMarkdown(moved); got != body {
		t.Fatalf("the move changed the words: %q", got)
	}
	if moved.Collection != to.ID || len(moved.Folder) == 0 || moved.Folder[0] != "Ledger notes" {
		t.Fatalf("the move did not change the collection: %+v", moved)
	}
	snap, err := v.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Pages) != 1 || snap.Pages[0].ID != published.ID || snap.Pages[0].Collection != to.ID {
		t.Fatalf("the Library lists the page elsewhere, or twice: %+v", snap.Pages)
	}
}

// A page the Library learned moves too, and its article stays its article:
// no empty human edit replaces what learning wrote.
func TestMovingALearnedPageKeepsItsArticle(t *testing.T) {
	v := editableVault(t)
	page, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	before := knowledge.PageMarkdown(page)
	to, err := v.CreateCollection("Elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	moved, err := v.MovePage(page.ID, page.Revision, to.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved.ID != page.ID || moved.Collection != to.ID || moved.Folder[0] != "Elsewhere" {
		t.Fatalf("moved = %+v", moved)
	}
	if knowledge.PageMarkdown(moved) != before {
		t.Fatalf("the move rewrote the article: %q", knowledge.PageMarkdown(moved))
	}
	if moved.HumanEdited {
		t.Fatal("the move recorded a human edit")
	}
	snap, err := v.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, head := range snap.Pages {
		if head.ID == page.ID {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("the move duplicated the page: %d heads", count)
	}
}

// A move is checked against the page's revision and a collection that exists;
// a draft stays a draft.
func TestMovingAPageChecksRevisionAndTargetAndKeepsADraftADraft(t *testing.T) {
	v := knowledge.Open(t.TempDir())
	if err := v.StartBuild(); err != nil {
		t.Fatal(err)
	}
	from, err := v.CreateCollection("Proof 3")
	if err != nil {
		t.Fatal(err)
	}
	to, err := v.CreateCollection("Ledger notes")
	if err != nil {
		t.Fatal(err)
	}
	draft, err := v.CreatePage(knowledge.PageCreate{Collection: from.ID, Title: "Proof 3 notes", Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v.MovePage(draft.ID, "stale", to.ID); !errors.Is(err, knowledge.ErrPageChanged) {
		t.Fatalf("stale move: %v", err)
	}
	if _, err = v.MovePage(draft.ID, draft.Revision, "collection:missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unknown collection: %v", err)
	}
	if _, err = v.MovePage("manual:missing", draft.Revision, to.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unknown page: %v", err)
	}
	moved, err := v.MovePage(draft.ID, draft.Revision, to.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !moved.Draft {
		t.Fatal("the move published a draft")
	}
}

// A page a person rewrote and then moved keeps their words and stays one page.
func TestMovingAHumanEditedPageKeepsTheirWords(t *testing.T) {
	v := editableVault(t)
	page, err := v.Read("page")
	if err != nil {
		t.Fatal(err)
	}
	body := "## Our decision\n\nUse the relay."
	if err := v.EditPage(page.ID, page.Revision, body); err != nil {
		t.Fatal(err)
	}
	edited, err := v.Read(page.ID)
	if err != nil {
		t.Fatal(err)
	}
	to, err := v.CreateCollection("Decisions")
	if err != nil {
		t.Fatal(err)
	}
	moved, err := v.MovePage(edited.ID, edited.Revision, to.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved.ID != edited.ID || moved.Collection != to.ID || moved.Folder[0] != "Decisions" {
		t.Fatalf("moved = %+v", moved)
	}
	if !moved.HumanEdited || knowledge.PageMarkdown(moved) != body {
		t.Fatalf("the move lost the person's edit: %+v", moved)
	}
}
