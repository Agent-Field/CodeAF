package serve

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const orgLibraryQuestionsMost = 500

var (
	errLibraryQuestionsFull = errors.New("the Library question log is full; close one first")
	errLibraryQuestionGone  = errors.New("that question is no longer open")
	errLibraryQuestionOwner = errors.New("only the author or operator can close this question")
)

// libraryQuestions is the organization's shared questions, newest first, a
// page at a time (?limit=, at most 50; ?before= the last page's next), with
// how many match, how many were asked today (?timezone=, UTC by default) and
// how many come after the page. A question whose asker is no longer in People
// is neither listed nor counted.
func (h *Handler) libraryQuestions(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.recallViewer(w, r); !ok {
		return
	}
	q := r.URL.Query()
	query := strings.ToLower(strings.TrimSpace(q.Get("query")))
	if len(query) > factory.OrgLibraryQuestionMost {
		h.fail(w, http.StatusUnprocessableEntity, "question search is at most 4000 bytes")
		return
	}
	loc := time.UTC
	if zone := q.Get("timezone"); zone != "" {
		var err error
		if loc, err = time.LoadLocation(zone); err != nil || zone == "Local" {
			h.fail(w, http.StatusUnprocessableEntity, "select an IANA timezone")
			return
		}
	}
	limit := libraryQuestionsPage
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > libraryQuestionsPage {
			h.fail(w, http.StatusUnprocessableEntity, "limit is 1 to 50 questions")
			return
		}
		limit = n
	}
	before, cursored, ok := libraryQuestionCursorOf(q.Get("before"))
	if !ok {
		h.fail(w, http.StatusUnprocessableEntity, "before is the next of an earlier page")
		return
	}
	similar := strings.TrimSpace(q.Get("similar_to"))
	if len(similar) > factory.OrgLibraryQuestionMost || similar != "" && (cursored || query != "") {
		h.fail(w, http.StatusUnprocessableEntity, "similar_to is one question of at most 4000 bytes, without query or before")
		return
	}
	rows, err := h.config.Store.OrgLibraryQuestions()
	if h.failed(w, err) {
		return
	}
	people := h.peopleSeenBy(r)
	matches := make([]factory.OrgLibraryQuestion, 0, len(rows))
	for _, row := range rows {
		if people[factory.NormalizeHandle(row.By)] && strings.Contains(strings.ToLower(row.Question), query) {
			matches = append(matches, row)
		}
	}
	slices.SortFunc(matches, libraryQuestionOrder)
	shared := map[string]int{}
	if similar != "" {
		words := questionWords(similar)
		close := matches[:0]
		for _, row := range matches {
			if n := sharedWords(words, questionWords(row.Question)); n > 0 {
				shared[row.ID] = n
				close = append(close, row)
			}
		}
		matches = close
		slices.SortStableFunc(matches, func(a, b factory.OrgLibraryQuestion) int { return cmp.Compare(shared[b.ID], shared[a.ID]) })
	}
	y, m, d := h.clock().In(loc).Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, loc)
	out := factory.OrgLibraryQuestions{Questions: []factory.OrgLibraryQuestionView{}, Total: len(matches)}
	for _, row := range matches {
		if !row.AskedAt.Before(midnight) {
			out.Today++
		}
	}
	start := 0
	if cursored {
		start = len(matches)
		for i, row := range matches {
			if libraryQuestionOrder(row, before) > 0 {
				start = i
				break
			}
		}
	}
	names := h.personNames()
	remaining := (1 << 20) - 4096
	end := start
	for _, row := range matches[start:] {
		view := libraryQuestionView(row, names)
		view.Shared = shared[row.ID]
		raw, err := json.Marshal(view)
		if h.failed(w, err) {
			return
		}
		if len(out.Questions) == limit {
			break
		}
		if len(raw)+1 > remaining {
			out.Truncated = true
			break
		}
		out.Questions = append(out.Questions, view)
		remaining -= len(raw) + 1
		end++
	}
	out.Earlier = len(matches) - end
	if out.Earlier > 0 && end > start && similar == "" {
		out.Next = libraryQuestionCursor(matches[end-1])
	}
	if out.Earlier > 0 && !out.Truncated {
		// A full page that leaves questions after it was cut at the page,
		// as the first fifty always were.
		out.Truncated = limit == libraryQuestionsPage
	}
	h.write(w, http.StatusOK, out)
}

// libraryQuestionsPage is the most questions one read lists.
const libraryQuestionsPage = 50

// libraryQuestionOrder is newest first, then by id.
func libraryQuestionOrder(a, b factory.OrgLibraryQuestion) int {
	return cmp.Or(b.AskedAt.Compare(a.AskedAt), cmp.Compare(a.ID, b.ID))
}

// libraryQuestionCursor names the place after a listed question.
func libraryQuestionCursor(row factory.OrgLibraryQuestion) string {
	return row.AskedAt.UTC().Format(time.RFC3339Nano) + " " + row.ID
}

func libraryQuestionCursorOf(raw string) (factory.OrgLibraryQuestion, bool, bool) {
	if raw == "" {
		return factory.OrgLibraryQuestion{}, false, true
	}
	at, id, found := strings.Cut(raw, " ")
	when, err := time.Parse(time.RFC3339Nano, at)
	if !found || err != nil || id == "" {
		return factory.OrgLibraryQuestion{}, false, false
	}
	return factory.OrgLibraryQuestion{ID: id, AskedAt: when}, true, true
}

// peopleSeenBy is everyone the caller sees in People: the organization's
// members and its operator.
func (h *Handler) peopleSeenBy(r *http.Request) map[string]bool {
	seen := map[string]bool{}
	for _, m := range h.memberList() {
		seen[factory.NormalizeHandle(m.Handle)] = true
	}
	if operator := h.operatorLogin(r); operator != "" {
		seen[factory.NormalizeHandle(operator)] = true
	}
	return seen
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

// questionStopWords are words too common to make two questions alike.
var questionStopWords = map[string]bool{"the": true, "and": true, "for": true, "are": true, "can": true, "how": true, "what": true,
	"why": true, "who": true, "when": true, "where": true, "does": true, "our": true, "you": true, "with": true, "this": true,
	"that": true, "from": true, "have": true, "has": true, "was": true, "were": true, "should": true, "would": true, "could": true, "into": true}

// questionWords are a question's distinct lowercase words of three or more
// letters or digits, less the stop words.
func questionWords(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 3 && !questionStopWords[w] {
			out[w] = true
		}
	}
	return out
}

// sharedWords is how many words two questions have in common.
func sharedWords(a, b map[string]bool) int {
	n := 0
	for w := range a {
		if b[w] {
			n++
		}
	}
	return n
}
