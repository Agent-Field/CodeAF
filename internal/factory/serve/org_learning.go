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
	out := orgLearningWire(v, p)
	if v.Operator {
		if out.Inputs, err = h.orgLearningInputs(p); h.failed(w, err) {
			return
		}
	}
	h.write(w, http.StatusOK, out)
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
	out := orgLearningWire(v, next)
	if out.Inputs, err = h.orgLearningInputs(next); h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, out)
}

// orgLearningInputs counts what learning would read under p, per admitted
// source. Chats are the agent tasks' working conversations, which everyone
// in the workstream already reads (OWNER-DECISIONS §8); a person's own chats
// and Afi's pane are private and never counted. A workstream that became
// private or left since the policy was set is skipped.
func (h *Handler) orgLearningInputs(p factory.OrgLearning) ([]api.OrgLearningInput, error) {
	all, err := h.config.Store.Workstreams()
	if err != nil {
		return nil, err
	}
	chats, jobs := 0, 0
	for _, id := range p.Workstreams {
		ws, found := all[id]
		if !found || ws.Private || ws.Space {
			continue
		}
		jobs += len(ws.Jobs)
		if !slices.Contains(p.Sources, factory.OrgLearnChats) {
			continue
		}
		tasks, err := h.config.Store.WorkstreamTasks(id)
		if err != nil {
			return nil, err
		}
		for _, t := range tasks {
			if factory.AgentDoes(t) {
				chats++
			}
		}
	}
	out := []api.OrgLearningInput{}
	for _, s := range p.Sources {
		row := api.OrgLearningInput{Source: s}
		switch s {
		case factory.OrgLearnChats:
			row.Count = chats
		case factory.OrgLearnJobs:
			row.Count = jobs
		}
		out = append(out, row)
	}
	return out, nil
}
