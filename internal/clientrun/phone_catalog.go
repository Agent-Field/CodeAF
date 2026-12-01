package clientrun

import (
	"context"
	"encoding/json"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

type phoneLibraryReader interface {
	KnowledgeSnapshot() (appwire.KnowledgeSnapshot, error)
	KnowledgeRead(string) (knowledge.PageDetail, error)
}

type phoneRunnerReader interface {
	PhoneFactoryRunners(context.Context) (api.Runners, error)
}

func hasPhoneCatalog(engine appwire.Engine, method string) bool {
	switch method {
	case clientproto.ReadLibrary:
		_, ok := engine.(phoneLibraryReader)
		return ok
	case "phone.runners":
		_, ok := engine.(phoneRunnerReader)
		return ok
	default:
		return true
	}
}

type phoneLibraryPage struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Collection string `json:"collection,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

func (r *Runner) phoneLibrary(raw json.RawMessage) (any, string) {
	var p struct {
		ID         string `json:"id"`
		Collection string `json:"collection"`
		After      string `json:"after"`
		Limit      int    `json:"limit"`
		Revision   string `json:"revision"`
	}
	if strictJSON(raw, &p) != nil || len(p.ID) > 240 || len(p.Collection) > 240 ||
		len(p.After) > 240 || len(p.Revision) > 240 || p.Limit < 0 || p.Limit > 20 ||
		p.ID != "" && (p.Collection != "" || p.Limit != 0) || p.ID == "" && p.Revision != "" {
		return nil, "bad_call"
	}
	reader, ok := r.cfg.Engine.(phoneLibraryReader)
	if !ok {
		return nil, "unavailable"
	}
	if p.ID != "" {
		page, err := reader.KnowledgeRead(p.ID)
		if isAppwireNotFound(err) || err == nil && page.Draft {
			return nil, "not_found"
		}
		if err != nil {
			return nil, "failed"
		}
		revision := phonefeed.Revision(page.EditableMarkdown)
		if p.Revision != "" && p.Revision != revision {
			return nil, "cursor_reset"
		}
		start := 0
		body := page.EditableMarkdown
		if p.After != "" {
			start, err = strconv.Atoi(p.After)
			if err != nil || start <= 0 || start >= len(body) || !utf8.RuneStart(body[start]) || p.Revision == "" {
				return nil, "bad_call"
			}
		}
		end := min(start+8192, len(body))
		for end < len(body) && !utf8.RuneStart(body[end]) {
			end--
		}
		out := map[string]any{"v": 1, "page": phoneLibraryPage{ID: page.ID, Title: page.Title, Collection: page.Collection},
			"markdown": body[start:end], "revision": revision}
		if end < len(body) {
			out["next"] = strconv.Itoa(end)
		}
		return out, ""
	}
	if p.Limit == 0 {
		p.Limit = 12
	}
	snapshot, err := reader.KnowledgeSnapshot()
	if err != nil {
		return nil, "failed"
	}
	if p.Collection == "" {
		return pageWork(snapshot.Collections, func(c knowledge.Collection) string { return c.ID }, func(knowledge.Collection) string { return "" }, p.After, p.Limit), ""
	}
	rows := []phoneLibraryPage{}
	for _, page := range snapshot.Pages {
		if !page.Draft && (p.Collection == "*" || p.Collection == page.Collection) {
			rows = append(rows, phoneLibraryPage{page.ID, page.Title, page.Collection, page.UpdatedAt})
		}
	}
	return pageWork(rows, func(p phoneLibraryPage) string { return p.ID }, func(phoneLibraryPage) string { return "" }, p.After, p.Limit), ""
}

type phoneRunner struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	State    string    `json:"state"`
	Reason   string    `json:"reason,omitempty"`
	Slots    int       `json:"slots"`
	Jobs     []int     `json:"jobs"`
	LastSeen time.Time `json:"last_seen"`
}

func (r *Runner) phoneRunners(raw json.RawMessage) (any, string) {
	var p struct {
		ID    string `json:"id"`
		After string `json:"after"`
		Limit int    `json:"limit"`
	}
	if strictJSON(raw, &p) != nil || len(p.ID) > 240 || len(p.After) > 240 ||
		p.Limit < 0 || p.Limit > 20 || p.ID != "" && (p.After != "" || p.Limit != 0) {
		return nil, "bad_call"
	}
	reader, ok := r.cfg.Engine.(phoneRunnerReader)
	if !ok {
		return nil, "unavailable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	directory, err := reader.PhoneFactoryRunners(ctx)
	if err != nil {
		return nil, "unavailable"
	}
	rows := make([]phoneRunner, 0, len(directory.Runners))
	for _, runner := range directory.Runners {
		if p.ID != "" && runner.ID != p.ID {
			continue
		}
		row := phoneRunner{runner.ID, runner.Name, runner.Kind, runner.State, runner.Reason, runner.Slots, runner.Jobs, runner.LastSeen}
		if p.ID != "" {
			return map[string]any{"v": 1, "runner": row}, ""
		}
		rows = append(rows, row)
	}
	if p.ID != "" {
		return nil, "not_found"
	}
	if p.Limit == 0 {
		p.Limit = 12
	}
	return pageWork(rows, func(r phoneRunner) string { return r.ID }, func(r phoneRunner) string { return r.State }, p.After, p.Limit), ""
}
