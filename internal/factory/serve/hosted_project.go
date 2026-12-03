package serve

import (
	"context"
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A CODING CHAT FILED IN A PROJECT IS A LINK, NOT A MOVE. The hosted chat keeps
// its registry row as it was (no parent, hostedRegistration), so who may view,
// steer or delete it, its shares and its sandbox are exactly what they were.
// The project's chat list shows it only to those the chat itself lets view it.
//
// Filing asks what starting a project chat there asks (createAgentChat: a
// signed-in person, an agent only when the policy lets agents create, the
// project visible, edit on it, not archived) plus managing the chat. A person's
// own space is not a project: a chat is taken out of its project instead.

const (
	hostedFileManage  = "Only this chat's owner, or someone it is shared with in full, can file it in a project."
	hostedFileNoEdit  = "Only the project's owner and those it is shared with for edit can file a coding chat in it."
	hostedFileSpace   = "A person's own space is not a project. Take the chat out of its project instead."
	hostedFileNoField = `Name the project to file the chat in, or "" to take it out.`

	// codingChatsHostWait is the most a project's chat list waits on the
	// chats' host for its coding rows' titles and states, all owners together.
	codingChatsHostWait = 3 * time.Second

	hostedFiledVerb   = "filed in a project"
	hostedUnfiledVerb = "taken out of a project"
)

func (h *Handler) hostedProjectRoutes() {
	h.route("/v1/hosted/sessions/{id}/project", map[string]http.HandlerFunc{http.MethodGet: h.hostedProjectRead, http.MethodPost: h.hostedProjectFile})
}

// hostedProjectRead is GET /v1/hosted/sessions/{id}/project. Whoever may view
// the chat reads where it is filed, and only a project they can see is named.
func (h *Handler) hostedProjectRead(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	v, ok := h.hostedViewer(w, r)
	if !ok {
		return
	}
	id, ok := hostedChatID(w, r)
	if !ok {
		return
	}
	chat, ok := h.resolveHostedChat(w, r, id, v)
	if !ok {
		return
	}
	// Operator metadata access does not count: where a chat is filed says
	// what it is about, like its title, so it travels only with a view of it.
	if !can(hostedWithoutOperator(v), chat.item, acl.VerbView) {
		hostedNoSuchChatWrite(w)
		return
	}
	links, err := h.config.Store.HostedProjects()
	if h.failed(w, err) {
		return
	}
	project := links[id]
	if project != "" {
		ws, found, err := h.config.Store.Workstream(project)
		if h.failed(w, err) {
			return
		}
		if !found || !v.canSee(ws) {
			project = ""
		}
	}
	h.write(w, http.StatusOK, api.HostedChatProject{ID: id, Project: project})
}

// hostedProjectFile is POST /v1/hosted/sessions/{id}/project {"project": "<ws id>"}:
// files the chat in that project, or takes it out of any with "".
func (h *Handler) hostedProjectFile(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	v, ok := h.hostedViewer(w, r)
	if !ok || !h.mayCreateResource(w, v) {
		return
	}
	id, ok := hostedChatID(w, r)
	if !ok {
		return
	}
	var body struct {
		Project *string `json:"project"`
	}
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Project == nil {
		h.fail(w, http.StatusUnprocessableEntity, hostedFileNoField)
		return
	}
	project := strings.TrimSpace(*body.Project)
	st := h.config.Store
	hs := h.config.Hosted.state
	// Deleting the chat takes the write lock, so no link outlives its chat.
	hs.registry.RLock()
	defer hs.registry.RUnlock()
	chat, ok := h.lookupHostedChat(w, r, id, v)
	if !ok {
		return
	}
	if !can(v, chat.item, acl.VerbView) {
		hostedNoSuchChatWrite(w)
		return
	}
	if !can(hostedWithoutOperator(v), chat.item, acl.VerbManage) {
		h.fail(w, http.StatusForbidden, hostedFileManage)
		return
	}
	if project != "" {
		ws, found, err := st.Workstream(project)
		if h.failed(w, err) {
			return
		}
		if !found || !v.canSee(ws) {
			h.fail(w, http.StatusNotFound, errWorkstreamGone.Error())
			return
		}
		if ws.Space {
			h.fail(w, http.StatusUnprocessableEntity, hostedFileSpace)
			return
		}
		if !v.canWrite(ws) {
			h.fail(w, http.StatusForbidden, hostedFileNoEdit)
			return
		}
		if ws.ArchivedAt != nil {
			h.fail(w, http.StatusConflict, workstreamArchivedWords)
			return
		}
	}
	before, err := st.SetHostedProject(id, project)
	if h.failed(w, err) {
		return
	}
	if before != project {
		verb := hostedFiledVerb
		if project == "" {
			verb = hostedUnfiledVerb
		}
		// The record names the chat and never its title or the project, so
		// it says no more than the chat's own row does to those who read it.
		h.recordOrg(r, record.ResourceAccessChanged, verb, orgObjectResource+store.SessionKind+"/"+id, "")
		h.publishAccessEvent(Ref{Kind: store.SessionKind, ID: id}, v.Handle, v.acc.audienceOf(chat.item))
	}
	h.write(w, http.StatusOK, api.HostedChatProject{ID: id, Project: project})
}

// dropHostedProject forgets the project a deleted chat was filed in. The
// chat is already gone, so a link that cannot be dropped is only logged: the
// project's list skips a link whose chat has no registry row.
func (h *Handler) dropHostedProject(id string) {
	if st := h.config.Store; st != nil {
		if _, err := st.SetHostedProject(id, ""); err != nil {
			log.Printf("hosted chats: the project link of deleted chat %s could not be dropped", id)
		}
	}
}

// codingChatsIn are the coding chats filed in ws that v may view under each
// chat's own access, newest activity first. Operator metadata access does not
// count: a row carries the chat's title, which travels only with a view of it.
// A chat whose host cannot be asked is still listed, without state or title.
func (h *Handler) codingChatsIn(r *http.Request, ws factory.OrgWorkstream, v Viewer) []api.CodingChat {
	st := h.config.Store
	if ws.Space || st == nil || h.config.Hosted == nil || h.config.Hosted.state == nil {
		return nil
	}
	links, err := st.HostedProjects()
	if err != nil {
		log.Printf("hosted chats: the projects coding chats are filed in could not be read: %v", err)
		return nil
	}
	var filed []accessResource
	for chat, project := range links {
		if project != ws.ID {
			continue
		}
		row, found, err := st.Resource(store.SessionKind, chat)
		if err != nil || !found || !hostedRegistration(row) {
			continue
		}
		filed = append(filed, h.registeredResource(row, factory.OrgWorkstream{}))
	}
	if len(filed) == 0 {
		return nil
	}
	v = hostedWithoutOperator(v)
	v.acc.prefetchResources(filed)
	nameOf := h.personNames()
	owners := map[string]map[string]api.CodingChat{}
	for _, res := range filed {
		if !can(v, res.item, acl.VerbView) {
			continue
		}
		owner := res.item.Owner.ID
		if owners[owner] == nil {
			owners[owner] = map[string]api.CodingChat{}
		}
		owners[owner][res.ref.ID] = api.CodingChat{ID: res.ref.ID, Owner: owner, OwnerName: nameOf(owner)}
	}
	out := []api.CodingChat{}
	hs := h.config.Hosted.state
	// The project's list never waits long on the chats' host: past this, the
	// rows go out without title or state.
	ctx, cancel := context.WithTimeout(r.Context(), codingChatsHostWait)
	defer cancel()
	for _, owner := range slices.Sorted(maps.Keys(owners)) {
		rows := owners[owner]
		status, _, body, err := hs.call(ctx, http.MethodGet, "/v1/sessions", owner, nil)
		var listing struct {
			Sessions []hostedStatusFields `json:"sessions"`
		}
		if err != nil || status != http.StatusOK || json.Unmarshal(body, &listing) != nil {
			for _, id := range slices.Sorted(maps.Keys(rows)) {
				out = append(out, rows[id])
			}
			continue
		}
		// The host listed this owner's chats, so one it does not list is gone.
		for _, s := range listing.Sessions {
			if row, ok := rows[s.ID]; ok {
				row.Title, row.State, row.LastActivity = s.Title, s.State, s.LastActive
				out = append(out, row)
			}
		}
	}
	slices.SortFunc(out, func(a, b api.CodingChat) int {
		if c := strings.Compare(b.LastActivity, a.LastActivity); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	return out
}
