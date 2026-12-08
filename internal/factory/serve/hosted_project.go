package serve

import (
	"context"
	"encoding/json"
	"errors"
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
// THE LINK IS THE ONE RECORD OF WHICH PROJECT A HOSTED CHAT IS IN
// (store.HostedProjects). Every door that says or changes it reads and writes
// that record and nothing else:
//
//	POST /v1/hosted/sessions/{id}/project      files it, "" takes it out   (fileHostedChat)
//	POST /v1/resources/session/{id}/move       files it                    (fileHostedChat)
//	POST /v1/hosted/sessions?workstream=<id>   starts it filed             (hostedCreate)
//	GET  /v1/hosted/sessions/{id}/project      reads it
//	GET  /v1/hosted/sessions                   each row's workstream
//	GET  /v1/resources/session/{id}            parent
//	GET  /v1/workstreams/{id}/chats            coding
//
// so a chat filed through one is filed for all of them. The registry row never
// holds the project: a registry parent is what a workstream's removal deletes
// and what a canvas or a project chat takes its audience from, and a hosted
// chat must do neither. A row an earlier build gave a parent is turned into a
// link when the server starts (adoptHostedPlacements).
//
// Filing asks what starting a project chat there asks (createAgentChat: a
// signed-in person, an agent only when the policy lets agents create, the
// project visible, edit on it, not archived) plus managing the chat. A person's
// own space is not a project: a chat is taken out of its project instead.

const (
	hostedFileManage  = "Only this chat's owner, or someone it is shared with in full, can file it in a project."
	hostedFileNoEdit  = "Only the project's owner and those it is shared with for edit can file a chat in it."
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
	// A chat that read a canvas this reader may not view is no chat to them
	// on any door (hosted_canvas.go), this one included.
	if !can(hostedWithoutOperator(v), chat.item, acl.VerbView) {
		hostedNoSuchChatWrite(w)
		return
	}
	if !h.mayReadHostedCanvasInputs(v, id, chat.owner) {
		h.hostedSourceRefused(w, v, chat.item)
		return
	}
	links, err := h.config.Store.HostedProjects()
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, api.HostedChatProject{ID: id, Project: h.visibleHostedProject(v, links[id])})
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
	if _, err := h.fileHostedChat(r, v, chat.item, id, project); h.hostedFileFailed(w, err) {
		return
	}
	h.write(w, http.StatusOK, api.HostedChatProject{ID: id, Project: project})
}

// hostedFileRefusal is a filing refused in plain words. It never names a
// project the caller cannot see.
type hostedFileRefusal struct {
	status int
	words  string
}

func (e hostedFileRefusal) Error() string { return e.words }

func (h *Handler) hostedFileFailed(w http.ResponseWriter, err error) bool {
	var refusal hostedFileRefusal
	if errors.Is(err, errHostedSourceClosed) {
		h.refuse(w, http.StatusForbidden, hostedSourceClosed, api.ReasonSourceUnavailable, "", nil, "")
		return true
	}
	if errors.As(err, &refusal) {
		h.fail(w, refusal.status, refusal.words)
		return true
	}
	return h.failed(w, err)
}

// hostedProjectTarget is project as somewhere v may file a chat: a project v
// can see and edit that is not archived. A person's own space is not one.
func (h *Handler) hostedProjectTarget(v Viewer, project string) (factory.OrgWorkstream, error) {
	ws, found, err := h.config.Store.Workstream(project)
	switch {
	case err != nil:
		return ws, err
	case !found || !v.canSee(ws):
		return ws, hostedFileRefusal{http.StatusNotFound, errWorkstreamGone.Error()}
	case ws.Space:
		return ws, hostedFileRefusal{http.StatusUnprocessableEntity, hostedFileSpace}
	case !v.canWrite(ws):
		return ws, hostedFileRefusal{http.StatusForbidden, hostedFileNoEdit}
	case ws.ArchivedAt != nil:
		return ws, hostedFileRefusal{http.StatusConflict, workstreamArchivedWords}
	}
	return ws, nil
}

// fileHostedChat is the one door a hosted chat's project changes through,
// whichever route asked: it files chat id in project, or takes it out of any
// with "". The caller holds the registry's lock (a delete takes the write
// lock, so no link outlives its chat) and has shown that v may view the chat.
//
// Managing the chat is asked of the caller's own access to it: an operator's
// metadata access does not file someone else's chat. ONLY THE LINK CHANGES:
// the chat's registry row, its grants, its computer, its Git identity and the
// space its spending counts in are not read or written here.
func (h *Handler) fileHostedChat(r *http.Request, v Viewer, chat Item, id, project string) (factory.OrgWorkstream, error) {
	var ws factory.OrgWorkstream
	if !can(hostedWithoutOperator(v), chat, acl.VerbManage) {
		return ws, hostedFileRefusal{http.StatusForbidden, hostedFileManage}
	}
	// Filing a chat shows it to the project's people, which is sharing it
	// further: someone the source rule closes the chat to may take it out of a
	// project and may not put it in one (READING A CHAT IS NOT MANAGING IT,
	// hosted_canvas.go).
	if project != "" && !h.mayReadHostedCanvasInputs(v, id, chat.Owner.ID) {
		return ws, errHostedSourceClosed
	}
	if project != "" {
		var err error
		if ws, err = h.hostedProjectTarget(v, project); err != nil {
			return ws, err
		}
	}
	// A first message checked against where the chat is filed holds this
	// lock until it is on its way (hosted_first_turn.go), so it lands before
	// this move or is refused after it, never in between.
	unlock := h.hostedPlacementLock(id)
	defer unlock()
	before, err := h.config.Store.SetHostedProject(id, project)
	if err != nil {
		return ws, err
	}
	if before != project {
		h.recordHostedFiled(r, id, project)
		h.publishAccessEvent(Ref{Kind: store.SessionKind, ID: id}, v.Handle, v.acc.audienceOf(chat))
	}
	return ws, nil
}

// recordHostedFiled writes a chat's new project in the organization's
// record. The record names the chat and never its title or the project, so
// it says no more than the chat's own row does to those who read it.
func (h *Handler) recordHostedFiled(r *http.Request, id, project string) {
	verb := hostedFiledVerb
	if project == "" {
		verb = hostedUnfiledVerb
	}
	h.recordOrg(r, record.ResourceAccessChanged, verb, orgObjectResource+store.SessionKind+"/"+id, "")
}

// hostedProjectLinks are the projects hosted chats are filed in, by chat. A
// record that cannot be read lists nothing and is logged: where a chat is
// filed is never a reason to refuse a list or a read of the chat itself.
func (h *Handler) hostedProjectLinks() map[string]string {
	if h.config.Store == nil {
		return nil
	}
	links, err := h.config.Store.HostedProjects()
	if err != nil {
		log.Printf("hosted chats: the projects hosted chats are filed in could not be read: %v", err)
		return nil
	}
	return links
}

// visibleHostedProject is project when it is still there and v can see it,
// else "": a chat's row never names a project its reader cannot open.
func (h *Handler) visibleHostedProject(v Viewer, project string) string {
	if project == "" {
		return ""
	}
	ws, found, err := h.config.Store.Workstream(project)
	if err == nil && found && v.canSee(ws) {
		return ws.ID
	}
	return ""
}

// adoptHostedPlacements turns a hosted chat's registry parent, which an
// earlier build wrote to place it in a project, into the link, and clears the
// parent. A chat that already has a link keeps it. Until a row is adopted it
// is still a hosted chat (hostedRegistration) and nothing reads its parent.
func (h *Handler) adoptHostedPlacements() {
	st := h.config.Store
	if st == nil {
		return
	}
	rows, err := st.Resources(store.SessionKind)
	if err != nil {
		log.Printf("hosted chats: older project placements could not be read: %v", err)
		return
	}
	links := h.hostedProjectLinks()
	for _, row := range rows {
		if row.Parent == (acl.Resource{}) || !hostedRegistration(row) {
			continue
		}
		project := row.Parent.ID
		err := st.WithResourceMove(func(move store.ResourceMove) error {
			if links[row.ID] == "" {
				if _, err := st.SetHostedProject(row.ID, project); err != nil {
					return err
				}
			}
			row.Parent = acl.Resource{}
			_, err := move.MoveResource(row, false)
			return err
		})
		if err != nil {
			log.Printf("hosted chats: the project placement of chat %s could not be turned into a link: %v", row.ID, err)
		}
	}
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
		log.Printf("hosted chats: the projects hosted chats are filed in could not be read: %v", err)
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
	// The chat is asked for without the operator's role. The source rule is
	// handed the caller as they are: it asks a chat's owner as themselves.
	caller := v
	v = hostedWithoutOperator(v)
	v.acc.prefetchResources(filed)
	nameOf := h.personNames()
	owners := map[string]map[string]api.CodingChat{}
	// One read of the canvas index answers for every chat filed here.
	sources := h.hostedCanvasSources()
	for _, res := range filed {
		// The row carries the chat's title, so it follows every rule the
		// chat's own list does: a view of the chat and of each canvas it read.
		if !can(v, res.item, acl.VerbView) || !sources.mayRead(caller, res.ref.ID, res.item.Owner.ID) {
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
