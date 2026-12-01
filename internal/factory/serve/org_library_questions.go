package serve

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const orgLibraryQuestionsMost = 500

var (
	errLibraryQuestionsFull = errors.New("the Library question log is full; close one first")
	errLibraryQuestionGone  = errors.New("that question is no longer open")
	errLibraryQuestionOwner = errors.New("only the author or operator can close this question")
)

func (h *Handler) libraryQuestions(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.recallViewer(w, r); !ok {
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
	if len(query) > factory.OrgLibraryQuestionMost {
		h.fail(w, http.StatusUnprocessableEntity, "question search is at most 4000 bytes")
		return
	}
	rows, err := h.config.Store.OrgLibraryQuestions()
	if h.failed(w, err) {
		return
	}
	matches := make([]factory.OrgLibraryQuestion, 0, len(rows))
	for _, row := range rows {
		if strings.Contains(strings.ToLower(row.Question), query) {
			matches = append(matches, row)
		}
	}
	slices.SortFunc(matches, func(a, b factory.OrgLibraryQuestion) int {
		return cmp.Or(b.AskedAt.Compare(a.AskedAt), cmp.Compare(a.ID, b.ID))
	})
	out := factory.OrgLibraryQuestions{Questions: []factory.OrgLibraryQuestionView{}}
	names := h.personNames()
	remaining := (1 << 20) - 4096
	for _, row := range matches {
		view := libraryQuestionView(row, names)
		raw, err := json.Marshal(view)
		if h.failed(w, err) {
			return
		}
		if len(out.Questions) == 50 || len(raw)+1 > remaining {
			out.Truncated = true
			break
		}
		out.Questions = append(out.Questions, view)
		remaining -= len(raw) + 1
	}
	h.write(w, http.StatusOK, out)
}

func libraryQuestionView(row factory.OrgLibraryQuestion, nameOf func(string) string) factory.OrgLibraryQuestionView {
	out := factory.OrgLibraryQuestionView{OrgLibraryQuestion: row}
	if name := nameOf(row.By); name != row.By {
		out.ByName = name
	}
	return out
}

func (h *Handler) addLibraryQuestion(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.recallViewer(w, r)
	if !ok {
		return
	}
	var body factory.OrgLibraryQuestionNew
	if !h.decode(w, r, &body, false) {
		return
	}
	question := strings.TrimSpace(body.Question)
	if question == "" || len(question) > factory.OrgLibraryQuestionMost {
		h.fail(w, http.StatusUnprocessableEntity, "enter a question of at most 4000 bytes")
		return
	}
	row := factory.OrgLibraryQuestion{ID: "lq_" + rand.Text(), Question: question, By: viewer, AskedAt: h.clock().UTC()}
	err := h.config.Store.EditOrgLibraryQuestions(func(rows map[string]factory.OrgLibraryQuestion) error {
		for _, old := range rows {
			if old.By == viewer && old.Question == question {
				row = old
				return nil
			}
		}
		if len(rows) >= orgLibraryQuestionsMost {
			return errLibraryQuestionsFull
		}
		rows[row.ID] = row
		return nil
	})
	if errors.Is(err, errLibraryQuestionsFull) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusCreated, libraryQuestionView(row, h.personNames()))
}

func (h *Handler) closeLibraryQuestion(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.recallViewer(w, r)
	if !ok {
		return
	}
	id, operator := r.PathValue("question"), h.isOperator(r)
	err := h.config.Store.EditOrgLibraryQuestions(func(rows map[string]factory.OrgLibraryQuestion) error {
		row, ok := rows[id]
		if !ok {
			return errLibraryQuestionGone
		}
		if row.By != viewer && !operator {
			return errLibraryQuestionOwner
		}
		delete(rows, id)
		return nil
	})
	switch {
	case errors.Is(err, errLibraryQuestionGone):
		h.fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errLibraryQuestionOwner):
		h.fail(w, http.StatusForbidden, err.Error())
	case !h.failed(w, err):
		w.WriteHeader(http.StatusNoContent)
	}
}
