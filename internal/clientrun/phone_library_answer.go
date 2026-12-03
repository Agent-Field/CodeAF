package clientrun

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/phoneaside"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

const phoneLibraryAnchor = "library:"

var errPhoneLibraryLarge = errors.New("response_too_large")

func phoneLibraryRevision(page knowledge.PageDetail) string {
	return phonefeed.Revision([]string{page.Title, page.Collection, page.EditableMarkdown})
}

func (r *Runner) quotePhoneLibrary(c Client, raw json.RawMessage) (any, string) {
	var p struct {
		PageID   string `json:"page_id"`
		Revision string `json:"revision"`
		Question string `json:"question"`
		Model    string `json:"model"`
	}
	if strictJSON(raw, &p) != nil || p.PageID == "" || len(p.PageID) > 240 || p.Model == "" {
		return nil, "bad_call"
	}
	if _, drive := r.permits(c.ID); !drive {
		return nil, "type_denied"
	}
	anchor := phoneaside.Anchor{ID: phoneLibraryAnchor + p.PageID, Revision: p.Revision}
	evidence, err := r.phoneLibraryEvidence(anchor)
	if err != nil {
		return nil, asideReason(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	model, _ := r.cfg.Engine.(phoneaside.Model)
	quote, err := r.asideQuotes.Issue(ctx, asideScope(c), phoneaside.Ask{Anchor: anchor, Question: p.Question, Model: p.Model}, evidence, r.cfg.Now(), model)
	return quote, asideReason(err)
}

func (r *Runner) phoneLibraryEvidence(anchor phoneaside.Anchor) (phoneaside.Evidence, error) {
	id := strings.TrimPrefix(anchor.ID, phoneLibraryAnchor)
	if !anchor.Valid() || id == "" {
		return phoneaside.Evidence{}, phoneaside.ErrInput
	}
	reader, ok := r.cfg.Engine.(phoneLibraryReader)
	if !ok {
		return phoneaside.Evidence{}, phoneaside.ErrMissing
	}
	page, err := reader.KnowledgeRead(id)
	if isAppwireNotFound(err) || err == nil && page.Draft {
		return phoneaside.Evidence{}, phoneaside.ErrMissing
	}
	if err != nil {
		return phoneaside.Evidence{}, err
	}
	if phoneLibraryRevision(page) != anchor.Revision {
		return phoneaside.Evidence{}, phoneaside.ErrStale
	}
	body := strings.TrimSpace(page.EditableMarkdown)
	if body == "" {
		return phoneaside.Evidence{}, phoneaside.ErrMissing
	}
	if len(body) > 6800 {
		return phoneaside.Evidence{}, errPhoneLibraryLarge
	}
	ref := phonefeed.Ref{Kind: "library_page", ID: id}
	facts := []phoneaside.Fact{}
	for body != "" {
		text := phonefeed.DisplayText(body, 700)
		facts = append(facts, phoneaside.Fact{Ref: ref, Text: text})
		body = body[len(text):]
	}
	return phoneaside.Capture(anchor, ref, page.Title, facts), nil
}
