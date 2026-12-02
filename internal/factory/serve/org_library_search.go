package serve

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/searchtext"
)

func (h *Handler) searchOrgLibrary(w http.ResponseWriter, r *http.Request) {
	v, ok := h.libraryCaller(w, r)
	if !ok {
		return
	}
	checkDeadline := func() bool {
		if r.Context().Err() != nil {
			h.fail(w, http.StatusRequestTimeout, "Library search was canceled")
			return false
		}
		return true
	}
	if !checkDeadline() {
		return
	}
	values := r.URL.Query()
	query := strings.TrimSpace(values.Get("query"))
	if query == "" || len(query) > 256 {
		h.fail(w, http.StatusUnprocessableEntity, "enter a Library search of at most 256 bytes")
		return
	}
	limit, _ := strconv.Atoi(values.Get("limit"))
	if limit < 1 || limit > 50 {
		limit = 8
	}
	pattern := regexp.MustCompile("(?i)" + regexp.QuoteMeta(query))
	lib, err := h.config.Store.OrgLibrary()
	if h.failed(w, err) {
		return
	}
	lib = lib.Published()
	pages := make([]factory.OrgLibraryPage, 0, len(lib))
	for _, p := range lib {
		pages = append(pages, p)
	}
	slices.SortFunc(pages, libraryOrder)
	out := api.OrgLibrarySearch{Pages: []api.OrgLibrarySearchHit{}}
	seeWS := h.workstreamsSeenBy(v)
	scope := values.Get("workstream")
	for _, page := range pages {
		if !checkDeadline() {
			return
		}
		var project string
		if page.From != nil {
			if _, visible := seeWS(page.From.Workstream); visible {
				project = page.From.Workstream
			}
		}
		if scope != "" && scope != project {
			continue
		}
		matches := searchtext.Field(pattern, "title", page.Title, false)
		matches = append(matches, searchtext.Field(pattern, "body", page.Body, true)...)
		if len(matches) == 0 {
			continue
		}
		out.Pages = append(out.Pages, api.OrgLibrarySearchHit{
			ID: page.ID, Title: page.Title, FromWorkstream: project, UpdatedAt: page.UpdatedAt, Matches: matches,
		})
		if len(out.Pages) == limit {
			break
		}
	}
	if checkDeadline() {
		h.write(w, http.StatusOK, out)
	}
}
