package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// DONE NEEDS A REAL DELIVERABLE (usability walkthrough 2026-12-19, #59;
// design note Fix 2, point 2). The write-up reached Done twice on a one-line
// stub while the real text sat in a suggestion nobody could keep. So a run's
// "done" is checked against what it made first:
//
//   - A document it may rewrite that is empty is refused, with how to fill it.
//   - Its own suggested edits on such a document that nobody kept are refused
//     too: it made the document, so it writes the text into it.
//   - Its suggested edits on a document a person made or edited are its only
//     way to change it; they are named in the review instead (waiting).
//
// files are the task's result files, for its review to name.
func (d *agentDoor) deliverableOf(ctx context.Context, results []factory.TaskResult) (files, waiting []string, err error) {
	var suggested []suggestionPart
	read := false
	for _, r := range results {
		if r.FileID == "" {
			continue
		}
		f, ws, ferr := d.fileOf(ctx, r.FileID, false)
		if ferr != nil {
			// The task route refuses a result that is not a live file.
			continue
		}
		files = append(files, f.ID)
		if f.Kind != factory.FileDocument || f.PageID == "" {
			continue
		}
		page, ok := pageOf(ws, f.PageID)
		if !ok {
			continue
		}
		if f.AgentMayEdit() && strings.TrimSpace(page.BodyMD) == "" {
			return nil, nil, fmt.Errorf("the document %q is empty: write what the task asks for into it with ws_file_create (set file), then set the task done", page.Title)
		}
		if !read {
			if suggested, err = d.suggestionsOn(ws.ID); err != nil {
				return nil, nil, err
			}
			read = true
		}
		if !proposedByAgent(suggested, page.ID) {
			continue
		}
		if f.AgentMayEdit() {
			return nil, nil, fmt.Errorf("your suggested edits on %q are not kept, so the document does not hold them: rewrite it with ws_file_create (set file) and its whole text, then set the task done", page.Title)
		}
		waiting = append(waiting, quoteTitle(page.Title))
	}
	return files, waiting, nil
}

// suggestionsOn is every suggestion kept in workstream ws.
func (d *agentDoor) suggestionsOn(ws string) ([]suggestionPart, error) {
	kept, err := d.h.config.Store.Parts(ws, store.PartSuggestions)
	if err != nil {
		return nil, err
	}
	out := make([]suggestionPart, 0, len(kept))
	for _, p := range kept {
		var s suggestionPart
		if json.Unmarshal(p.Doc, &s) == nil {
			out = append(out, s)
		}
	}
	return out, nil
}

// proposedByAgent is whether an agent's suggestion on page still has an edit
// nobody kept or dropped.
func proposedByAgent(list []suggestionPart, page string) bool {
	for _, s := range list {
		if !s.Agent || s.PageID != page {
			continue
		}
		for _, e := range s.Edits {
			if e.State == "proposed" {
				return true
			}
		}
	}
	return false
}

// quoteTitle is s in curly quotes, as a review's words name a document.
func quoteTitle(s string) string { return "“" + s + "”" }
