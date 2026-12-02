package serve

import (
	"net/http"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── WHAT THE ORGANIZATION'S LIBRARY MAY LEARN FROM (factory/org_learning.go) ──
//
//	GET /v1/library/learning   every member reads whether learning is on
//	PUT /v1/library/learning   the operator sets the whole policy
//
// Off until the operator opts in. Only the operator learns which workstreams
// it reads. A private workstream or a person's own space is never admitted.

func (h *Handler) orgLearningRoutes() {
	h.route("/v1/library/learning", map[string]http.HandlerFunc{http.MethodGet: h.orgLearning, http.MethodPut: h.setOrgLearning})
}

func orgLearningWire(v Viewer, p factory.OrgLearning) api.OrgLearning {
	out := api.OrgLearning{On: p.On, Sources: append([]string{}, p.Sources...), WorkstreamCount: len(p.Workstreams), ReviewFirst: true, SetBy: p.SetBy}
	if !p.SetAt.IsZero() {
		out.SetAt = p.SetAt.UTC().Format(time.RFC3339Nano)
	}
	if v.Operator {
		out.Workstreams = append([]string{}, p.Workstreams...)
	}
	return out
}

func (h *Handler) orgLearning(w http.ResponseWriter, r *http.Request) {
	v, ok := h.libraryCaller(w, r)
	if !ok {
		return
	}
	p, err := h.config.Store.OrgLearning()
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, orgLearningWire(v, p))
}

func (h *Handler) setOrgLearning(w http.ResponseWriter, r *http.Request) {
	v, ok := h.libraryCaller(w, r)
	if !ok {
		return
	}
	if !v.Operator {
		h.fail(w, http.StatusForbidden, "only the operator decides what the organization's Library learns from")
		return
	}
	var body api.OrgLearningSet
	if !h.decode(w, r, &body, false) {
		return
	}
	sources := []string{}
	for _, s := range factory.OrgLearningSources {
		if slices.Contains(body.Sources, s) {
			sources = append(sources, s)
		}
	}
	for _, s := range body.Sources {
		if !slices.Contains(factory.OrgLearningSources, s) {
			h.fail(w, http.StatusUnprocessableEntity, "learning reads chats, jobs or drive")
			return
		}
	}
	if len(body.Workstreams) > api.OrgLearningWorkstreamsMost {
		h.fail(w, http.StatusUnprocessableEntity, "choose at most 200 workstreams")
		return
	}
	all, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	streams := slices.Clone(body.Workstreams)
	slices.Sort(streams)
	streams = slices.Compact(streams)
	for _, id := range streams {
		ws, found := all[id]
		if !found || ws.Private || ws.Space {
			h.fail(w, http.StatusUnprocessableEntity, "learning reads only the organization's shared workstreams")
			return
		}
	}
	next := factory.OrgLearning{On: body.On, Sources: sources, Workstreams: streams, SetBy: v.Handle, SetAt: time.Now().UTC()}
	if h.failed(w, h.config.Store.SetOrgLearning(next)) {
		return
	}
	h.write(w, http.StatusOK, orgLearningWire(v, next))
}
