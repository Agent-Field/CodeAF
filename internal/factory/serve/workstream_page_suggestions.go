package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ── A PERSON'S SUGGESTED EDIT ON A PAGE ────────────────────────────────────
//
// The workstream's agent suggests a change to a person's document with
// ws_file_suggest; a person who may comment but not edit suggests one here
// (api.FeatureOrgPageSuggestComment). Both are the same part, kept in the
// workstream's suggestions, drawn on the page with Keep and Drop beside each
// edit:
//
//   - COMMENT SUGGESTS. A person with the comment verb (or edit) makes one,
//     and the server keeps them as its author (the part's by, and author).
//   - THE WORDS ARE KEPT AS POSTED, as a comment's anchor is: the page is a
//     live document the server never parses, and its Markdown mirror lags
//     what the person reads, so the client finds each edit's words again on
//     every read and a Keep writes only what is still there.
//   - EDIT DECIDES. Keep and Drop take edit, but the suggestion's own author
//     may withdraw it with comment: mark its proposed edits "dropped" and
//     change nothing else.

var (
	errSuggestionNotYours = errors.New("only someone who can edit this project keeps or drops a suggestion; its author may withdraw their own")

	errSuggestionEdits   = workstreamInvalid("a suggestion has 1 to 50 edits")
	errSuggestionFind    = workstreamInvalid("each edit quotes 1–4000 bytes of the page's words in find")
	errSuggestionReplace = workstreamInvalid("an edit's replace is at most 16384 bytes")
	errSuggestionSame    = workstreamInvalid("an edit changes nothing when its replace is the same as its find")
	errSuggestionWhy     = workstreamInvalid("a suggestion's why is at most 2000 bytes")
)

// personSuggestion is body checked, as the part keeps its edits.
func personSuggestion(body api.PageSuggestionNew) (string, []suggestedEdit, error) {
	why := strings.TrimSpace(body.Why)
	switch {
	case len(why) > api.PageSuggestionWhyMost:
		return "", nil, errSuggestionWhy
	case len(body.Edits) == 0 || len(body.Edits) > api.PageSuggestionEditsMost:
		return "", nil, errSuggestionEdits
	case body.BaseVersion < 0:
		return "", nil, workstreamInvalid("base_version is the document's rev you read, 0 or more")
	}
	edits := make([]suggestedEdit, 0, len(body.Edits))
	for i, e := range body.Edits {
		ewhy := strings.TrimSpace(e.Why)
		switch {
		case strings.TrimSpace(e.Find) == "" || len(e.Find) > api.PageSuggestionFindMost:
			return "", nil, errSuggestionFind
		case len(e.Replace) > api.PageSuggestionReplaceMost:
			return "", nil, errSuggestionReplace
		case e.Find == e.Replace:
			return "", nil, errSuggestionSame
		case len(ewhy) > api.PageSuggestionWhyMost:
			return "", nil, errSuggestionWhy
		}
		edits = append(edits, suggestedEdit{ID: "e" + strconv.Itoa(i+1), Find: e.Find, Replace: e.Replace,
			Why: firstNonEmpty(ewhy, why), State: "proposed"})
	}
	return why, edits, nil
}

// suggestOnPage keeps a suggested edit on one page by the caller.
func (h *Handler) suggestOnPage(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.talkablePart(w, r)
	if !ok {
		return
	}
	page, ok := h.pageIn(w, r, ws)
	if !ok {
		return
	}
	var body api.PageSuggestionNew
	if !h.decode(w, r, &body, false) {
		return
	}
	why, edits, err := personSuggestion(body)
	if h.partRefused(w, err) {
		return
	}
	kept, err := h.config.Store.Parts(ws.ID, store.PartSuggestions)
	if h.failed(w, err) {
		return
	}
	if len(kept) >= partListMost {
		h.fail(w, http.StatusUnprocessableEntity, "a workstream keeps at most 500 of these")
		return
	}
	now := h.clock()
	_, agent := agentCallOf(r)
	by := h.taskBy(r, v)
	doc, err := json.Marshal(suggestionPart{PageID: page.ID, BaseVersion: body.BaseVersion, Why: why, Agent: agent,
		CreatedAt: now.UTC().Format(time.RFC3339Nano), Author: &by, Edits: edits})
	if h.failed(w, err) {
		return
	}
	if len(doc) > partDocMost {
		h.partRefused(w, errPartTooLarge)
		return
	}
	id, err := cell.NewID(now)
	if h.failed(w, err) {
		return
	}
	p, err := h.config.Store.PutPart(ws.ID, store.PartSuggestions, suggestionsPart.prefix+id, 0, v.Handle, now, doc)
	if h.partRefused(w, err) {
		return
	}
	h.recordWorkstream(r, ws.ID, "added suggestion", p.ID)
	h.publishWorkstreamPart(ws, store.PartSuggestions, p.ID, h.orgActor(r), p.Rev, false)
	h.write(w, http.StatusCreated, partWire(ws.ID, p))
}

// withdrawsOwnSuggestion is whether next, the suggestion cur would become, is
// cur's own author withdrawing it: a person (never an agent on their behalf)
// who made it, a suggestion no agent made, and nothing changed but proposed
// edits marked "dropped" and when they were decided.
func withdrawsOwnSuggestion(v wsViewer, cur store.Part, next json.RawMessage) bool {
	if v.Agent != nil || v.Handle == "" || factory.NormalizeHandle(cur.By) != factory.NormalizeHandle(v.Handle) {
		return false
	}
	var was, will map[string]any
	if json.Unmarshal(cur.Doc, &was) != nil || json.Unmarshal(next, &will) != nil || was == nil || will == nil {
		return false
	}
	if agent, _ := was["agent"].(bool); agent {
		return false
	}
	before, _ := was["edits"].([]any)
	after, _ := will["edits"].([]any)
	if len(before) != len(after) {
		return false
	}
	for i := range after {
		old, _ := before[i].(map[string]any)
		edit, _ := after[i].(map[string]any)
		if old == nil || edit == nil {
			return false
		}
		state, _ := old["state"].(string)
		if edit["state"] != "dropped" || state != "" && state != "proposed" {
			continue
		}
		// A withdrawn edit reads as it did before, so what is left to
		// compare is everything the author may not change.
		for _, key := range []string{"state", "decided_at"} {
			if kept, ok := old[key]; ok {
				edit[key] = kept
			} else {
				delete(edit, key)
			}
		}
	}
	return reflect.DeepEqual(was, will)
}
