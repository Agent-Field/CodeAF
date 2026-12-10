package serve

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

var errTaskPageSharingNeedsPerson = errors.New("Only a person can change what tasks can read.")

// An unset setting keeps the existing direct file access rules, but only an
// explicit yes puts the page's words into every task's context.
func taskPageShared(p factory.WorkstreamPage) bool {
	return p.ReadByJobs != nil && *p.ReadByJobs
}

func taskPageRestricted(p factory.WorkstreamPage) bool {
	return p.ReadByJobs != nil && !*p.ReadByJobs
}

func (d *agentDoor) readsForTask() bool { return d.runTask != "" || d.taskContext }

func (h *Handler) sharedTaskPages(ws factory.OrgWorkstream) ([]factory.WorkstreamPage, error) {
	if !slices.ContainsFunc(ws.Pages, taskPageShared) {
		return nil, nil
	}
	scopes, err := h.projectReadScopes(ws.ID)
	if err != nil {
		return nil, err
	}
	live, err := h.liveProjectPages(ws, scopes)
	if err != nil {
		return nil, err
	}
	var pages []factory.WorkstreamPage
	for _, p := range ws.Pages {
		if taskPageShared(p) && live[p.ID] && strings.TrimSpace(p.BodyMD) != "" {
			pages = append(pages, p)
		}
	}
	return pages, nil
}

func (h *Handler) projectTaskContext(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	if v.Handle == "" || v.Agent != nil || isBotCall(r) {
		h.fail(w, http.StatusForbidden, "Task context needs a signed-in person.")
		return
	}
	pages, err := h.sharedTaskPages(ws)
	if h.failed(w, err) {
		return
	}
	out := api.ProjectTaskContext{Pages: []api.TaskContextPage{}}
	left := taskPacketBytes
	for _, p := range pages {
		markdown := cutBytes(p.BodyMD, left)
		if markdown == "" {
			break
		}
		left -= len(markdown)
		out.Pages = append(out.Pages, api.TaskContextPage{ID: p.ID, Title: p.Title, Markdown: markdown})
	}
	h.write(w, http.StatusOK, out)
}
