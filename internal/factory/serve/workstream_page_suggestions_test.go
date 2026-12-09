package serve

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// suggestionRead is a suggestion part as a client reads it.
type suggestionRead struct {
	ID          string `json:"id"`
	Rev         int    `json:"rev"`
	By          string `json:"by"`
	PageID      string `json:"page_id"`
	BaseVersion int    `json:"base_version"`
	Why         string `json:"why"`
	Agent       bool   `json:"agent"`
	Author      *struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"author"`
	Edits []map[string]any `json:"edits"`
}

var cafeSuggestion = api.PageSuggestionNew{Why: "It is the second build", BaseVersion: 3,
	Edits: []api.PageSuggestionEdit{{Find: "café build", Replace: "second café build"}, {Find: "Friday", Replace: "Monday", Why: "the shop is shut"}}}

// A COMMENTER SUGGESTS AN EDIT (api.FeatureOrgPageSuggestComment): the
// comment verb keeps a find/replace suggestion on the page with them as its
// author, the same part the agent's ws_file_suggest makes and every reader
// lists. View alone cannot, and a suggestion that contradicts itself is
// refused; its words are never checked against the page.
func TestACommenterSuggestsAnEditOnAPage(t *testing.T) {
	o, path, page := commentOrg(t, "comment")
	var made suggestionRead
	o.do(t, "abir", http.MethodPost, path+"/pages/"+page+"/suggestions", -1, cafeSuggestion, 201, &made)
	if made.ID == "" || made.Rev != 1 || made.By != "abir" || made.PageID != page || made.BaseVersion != 3 || made.Agent ||
		made.Why != "It is the second build" || made.Author == nil || made.Author.Kind != "person" || made.Author.ID != "abir" || made.Author.Name == "" {
		t.Fatalf("made %+v", made)
	}
	if len(made.Edits) != 2 || made.Edits[0]["id"] != "e1" || made.Edits[0]["find"] != "café build" || made.Edits[0]["state"] != "proposed" ||
		made.Edits[0]["why"] != "It is the second build" || made.Edits[1]["why"] != "the shop is shut" {
		t.Fatalf("edits %+v", made.Edits)
	}
	var list struct {
		Suggestions []suggestionRead `json:"suggestions"`
	}
	o.do(t, "santosh", http.MethodGet, path+"/suggestions?page="+page, -1, nil, 200, &list)
	if len(list.Suggestions) != 1 || list.Suggestions[0].ID != made.ID {
		t.Fatalf("listed %+v", list.Suggestions)
	}

	bad := cafeSuggestion
	bad.Edits = nil
	o.do(t, "abir", http.MethodPost, path+"/pages/"+page+"/suggestions", -1, bad, 422, nil)
	bad.Edits = []api.PageSuggestionEdit{{Find: "Friday", Replace: "Friday"}}
	o.do(t, "abir", http.MethodPost, path+"/pages/"+page+"/suggestions", -1, bad, 422, nil)
	bad.Edits = []api.PageSuggestionEdit{{Find: " ", Replace: "x"}}
	o.do(t, "abir", http.MethodPost, path+"/pages/"+page+"/suggestions", -1, bad, 422, nil)
	o.do(t, "abir", http.MethodPost, path+"/pages/pg_nope/suggestions", -1, cafeSuggestion, 404, nil)
	// Words the page does not say (its mirror is empty) are kept anyway.
	o.do(t, "abir", http.MethodPost, path+"/pages/"+page+"/suggestions", -1, api.PageSuggestionNew{Edits: []api.PageSuggestionEdit{{Find: "nowhere", Replace: ""}}}, 201, nil)
	// The generic route still takes edit.
	o.do(t, "abir", http.MethodPost, path+"/suggestions", -1, map[string]any{"page_id": page}, 403, nil)

	viewer, vpath, vpage := commentOrg(t, "view")
	viewer.do(t, "abir", http.MethodPost, vpath+"/pages/"+vpage+"/suggestions", -1, cafeSuggestion, 403, nil)
}

// KEEP AND DROP TAKE EDIT, BUT ITS AUTHOR WITHDRAWS IT. A commenter marks
// their own suggestion's proposed edits dropped and changes nothing else;
// they cannot keep it, change it while withdrawing it, or withdraw anyone
// else's, nor one an agent made in their name. Edit keeps or drops any.
func TestOnlyEditDecidesASuggestionButItsAuthorWithdrawsIt(t *testing.T) {
	o, path, page := commentOrg(t, "comment")
	var mine, theirs suggestionRead
	o.do(t, "abir", http.MethodPost, path+"/pages/"+page+"/suggestions", -1, cafeSuggestion, 201, &mine)
	o.do(t, "santosh", http.MethodPost, path+"/pages/"+page+"/suggestions", -1, cafeSuggestion, 201, &theirs)
	marked := func(s suggestionRead, state string, extra map[string]any) map[string]any {
		edits := make([]map[string]any, len(s.Edits))
		for i, e := range s.Edits {
			c := map[string]any{}
			for k, v := range e {
				c[k] = v
			}
			c["state"], c["decided_at"] = state, "2026-10-11T12:00:30Z"
			edits[i] = c
		}
		body := map[string]any{"edits": edits}
		for k, v := range extra {
			body[k] = v
		}
		return body
	}
	at := func(id string) string { return path + "/suggestions/" + id }

	o.do(t, "abir", http.MethodPatch, at(mine.ID), mine.Rev, marked(mine, "kept", nil), 403, nil)
	o.do(t, "abir", http.MethodPatch, at(mine.ID), mine.Rev, marked(mine, "dropped", map[string]any{"why": "changed my mind"}), 403, nil)
	o.do(t, "abir", http.MethodPatch, at(theirs.ID), theirs.Rev, marked(theirs, "dropped", nil), 403, nil)
	var withdrawn suggestionRead
	o.do(t, "abir", http.MethodPatch, at(mine.ID), mine.Rev, marked(mine, "dropped", nil), 200, &withdrawn)
	if withdrawn.Rev != 2 || withdrawn.By != "abir" || len(withdrawn.Edits) != 2 || withdrawn.Edits[0]["state"] != "dropped" || withdrawn.Edits[1]["state"] != "dropped" {
		t.Fatalf("withdrawn %+v", withdrawn)
	}
	// A dropped edit stays dropped: its author cannot bring it back.
	o.do(t, "abir", http.MethodPatch, at(mine.ID), withdrawn.Rev, marked(withdrawn, "proposed", nil), 403, nil)

	var kept suggestionRead
	o.do(t, "santosh", http.MethodPatch, at(theirs.ID), theirs.Rev, marked(theirs, "kept", nil), 200, &kept)
	if kept.Edits[0]["state"] != "kept" {
		t.Fatalf("kept %+v", kept)
	}

	// An agent's suggestion made while abir asked carries his handle as its
	// by, and is still not his to withdraw.
	ws := path[len("/v1/workstreams/"):]
	doc, _ := json.Marshal(suggestionPart{PageID: page, Why: "Afi", Agent: true, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Edits: []suggestedEdit{{ID: "e1", Find: "a", Replace: "b", State: "proposed"}}})
	agents, err := o.st.PutPart(ws, store.PartSuggestions, "sg_agent", 0, "abir", time.Now(), doc)
	if err != nil {
		t.Fatal(err)
	}
	var read suggestionRead
	_ = json.Unmarshal(partWire(ws, agents), &read)
	o.do(t, "abir", http.MethodPatch, at("sg_agent"), agents.Rev, marked(read, "dropped", nil), 403, nil)
}
