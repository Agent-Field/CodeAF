package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/searchtext"
)

const searchRefBudget = (1 << 20) - 4096

func (h *Handler) searchRefRoutes() {
	for path, handler := range map[string]http.HandlerFunc{
		"/work": h.searchRefWork, "/people": h.peopleDirectory, "/me": h.searchRefMe,
		"/workstreams/{id}": h.searchRefProject, "/workstreams/{id}/tasks/{tid}": h.searchRefTask,
		"/workstreams/{id}/files": h.searchRefFile, "/workstreams/{id}/chats": h.searchRefChat,
		"/workstreams/{id}/agent": h.searchRefMessage, "/jobs/{id}": h.searchRefJob,
		"/workstreams/{id}/messages": h.searchRefChatMessages, "/workstreams/{id}/messages/around": h.searchRefChatWindow,
		"/workstreams/{id}/agents": h.listWorkstreamAgents, "/agents": h.listOrgAgents,
		"/teams": h.listTeams, "/library/{page}": h.searchRefLibraryPage,
		"/collaboration": h.peopleCollaboration,
	} {
		pattern := "/v1/searchref" + path
		h.markPassiveRead(http.MethodGet, pattern)
		h.read(pattern, handler)
	}
	for _, path := range []string{"/v1/library/search", "/v1/library/questions"} {
		h.markPassiveRead(http.MethodGet, path)
	}
	h.markPassiveRead(http.MethodGet, "/v1/searchref/library/search")
	h.read("/v1/searchref/library/search", h.searchOrgLibrary)
}

func searchRefRows[T any](rows []T, count, budget int) ([]T, bool) {
	for i, row := range rows {
		raw, err := json.Marshal(row)
		if err != nil || i == count || len(raw)+1 > budget {
			return rows[:i], true
		}
		budget -= len(raw) + 1
	}
	return rows, false
}

func (h *Handler) searchRefWrite(w http.ResponseWriter, out any) {
	raw, err := json.Marshal(out)
	if h.failed(w, err) {
		return
	}
	if len(raw) > searchRefBudget {
		h.fail(w, http.StatusRequestEntityTooLarge, "saved reference is too large")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

func (h *Handler) searchRefMe(w http.ResponseWriter, r *http.Request) {
	handle, err := h.callerHandle(r)
	if !h.failed(w, err) {
		h.write(w, http.StatusOK, struct {
			Handle string `json:"handle"`
		}{handle})
	}
}

func (h *Handler) searchRefJobs(r *http.Request) (map[string]map[int]factory.Item, error) {
	items, err := passiveReadOf(r).jobs()
	if err != nil {
		return nil, err
	}
	member, err := h.config.Store.JobWorkstreams()
	if err != nil {
		return nil, err
	}
	sight := h.jobSight(r)
	out := map[string]map[int]factory.Item{}
	for _, it := range items {
		if err := r.Context().Err(); err != nil {
			return nil, err
		}
		ws := h.jobWorkstreamOf(it, member)
		if ws != "" && h.repoVisible(r, itemRepo(it)) && sight(it) {
			if out[ws] == nil {
				out[ws] = map[int]factory.Item{}
			}
			out[ws][it.ID] = it
		}
	}
	return out, nil
}

func (h *Handler) searchRefTasks(ws factory.OrgWorkstream, jobs map[int]factory.Item) ([]factory.WorkstreamTask, error) {
	st := h.config.Store
	kept, err := st.WorkstreamTasks(ws.ID)
	if err != nil {
		return nil, err
	}
	hidden, err := st.HiddenTaskIDs(ws.ID)
	if err != nil {
		return nil, err
	}
	return overlayTaskRows(ws, kept, jobs, hidden), nil
}

func (h *Handler) searchRefWork(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
	if len(query) > 257 {
		h.fail(w, http.StatusUnprocessableEntity, "work search is limited to 257 bytes")
		return
	}
	people := make(map[string]bool)
	if handles := r.URL.Query()["person"]; len(handles) > 100 {
		h.fail(w, http.StatusUnprocessableEntity, "related work is limited to 100 people")
		return
	} else {
		for _, handle := range handles {
			if handle = factory.NormalizeHandle(handle); handle != "" {
				people[handle] = true
			}
		}
	}
	askedBy := factory.NormalizeHandle(r.URL.Query().Get("asked_by"))
	asksPerTask := 32
	if askedBy != "" {
		// The dedicated Ask summary can show up to 50 eligible rows.
		asksPerTask = 50
	}
	v, err := h.wsViewer(r)
	if h.failed(w, err) {
		return
	}
	work, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	jobs, err := h.searchRefJobs(r)
	if h.failed(w, err) || h.authFailed(w, r) {
		return
	}
	out := api.WorkHome{Workstreams: []api.WorkHomeRow{}, Tasks: []factory.WorkstreamTask{}, People: []api.WorkstreamMember{}}
	projects := make([]factory.OrgWorkstream, 0, len(work))
	scope := r.URL.Query().Get("workstream")
	for _, ws := range work {
		if (scope == "" || ws.ID == scope) && ws.ArchivedAt == nil && inWorkstream(v, ws) {
			projects = append(projects, ws)
		}
	}
	slices.SortFunc(projects, func(a, b factory.OrgWorkstream) int { return strings.Compare(a.ID, b.ID) })
	ctx := r.Context()
	if ctx.Err() != nil {
		return
	}
	ids := make([]string, 0, len(projects))
	for _, ws := range projects {
		ids = append(ids, ws.ID)
	}
	kept, batchErr := h.config.Store.WorkstreamTasksOf(ctx, ids)
	if ctx.Err() != nil {
		return
	}
	var hidden map[string]map[string]bool
	if batchErr == nil {
		hidden, batchErr = h.config.Store.HiddenTaskIDsOf(ctx, ids)
		if ctx.Err() != nil {
			return
		}
	}
	const projectsMost, tasksMost = 100, 500
	var projectHits [3][]api.WorkHomeRow
	var taskHits [3][]factory.WorkstreamTask
	nameOf := h.personNames()
	for _, ws := range projects {
		if r.Context().Err() != nil {
			return
		}
		if rank := searchRefRank(ws.Name, query); askedBy == "" && rank < len(projectHits) {
			row := api.WorkHomeRow{WorkstreamSummary: api.WorkstreamSummary{ID: ws.ID, Name: ws.Name, Stage: ws.Stage}}
			if query == "" {
				row.People = h.workstreamPeople(ws, nameOf)
			}
			if len(people) == 0 || slices.ContainsFunc(row.People, func(member api.WorkstreamMember) bool {
				return member.Kind == api.MemberPerson && people[factory.NormalizeHandle(member.ID)] ||
					slices.ContainsFunc(member.Members, func(id string) bool { return people[id] })
			}) {
				if len(projectHits[rank]) == projectsMost {
					out.Truncated = true
				} else {
					projectHits[rank] = append(projectHits[rank], row)
				}
			}
		}

		var tasks []factory.WorkstreamTask
		if batchErr != nil {
			// The individual reads preserve which project and table reports
			// the first failure when the kept data cannot be batched.
			tasks, err = h.searchRefTasks(ws, jobs[ws.ID])
			if h.failed(w, err) {
				return
			}
		} else {
			tasks = overlayTaskRows(ws, kept[ws.ID], jobs[ws.ID], hidden[ws.ID])
		}
		for _, task := range tasks {
			rank := searchRefRank(task.Title, query)
			if rank >= len(taskHits) {
				continue
			}
			slim := factory.WorkstreamTask{ID: task.ID, WS: task.WS, Title: task.Title, State: task.State}
			if query == "" {
				slim.Owner, slim.DoneBy = task.Owner, task.DoneBy
				if task.State == factory.TaskNeeds {
					for _, ask := range factory.OpenAsks(task) {
						if askedBy != "" || len(people) != 0 {
							if ask.ID == "" || ask.By == nil || ask.By.Kind != factory.TaskByPerson ||
								factory.NormalizeHandle(factory.AskDecider(task, ask).ID) != factory.NormalizeHandle(v.Handle) {
								continue
							}
							author := factory.NormalizeHandle(ask.By.ID)
							if askedBy != "" && askedBy != author || askedBy == "" && !people[author] {
								continue
							}
						}
						if len(slim.Asks) == asksPerTask {
							out.Truncated = true
							break
						}
						a := factory.TaskAsk{ID: ask.ID, Title: ask.Title, By: ask.By, Decider: ask.Decider, AskedAt: ask.AskedAt}
						slim.Asks = append(slim.Asks, a)
					}
				}
				if len(slim.Asks) == 0 && (askedBy != "" || len(people) != 0 &&
					!(task.Owner.Kind == factory.TaskOwnerPerson && people[factory.NormalizeHandle(task.Owner.ID)]) &&
					!(task.DoneBy.Kind == factory.TaskByPerson && people[factory.NormalizeHandle(task.DoneBy.ID)])) {
					continue
				}
			}
			if len(taskHits[rank]) == tasksMost {
				out.Truncated = true
				continue
			}
			taskHits[rank] = append(taskHits[rank], slim)
		}
	}
	for rank := range taskHits {
		out.Tasks = append(out.Tasks, taskHits[rank]...)
		out.Workstreams = append(out.Workstreams, projectHits[rank]...)
	}
	var tasksTruncated, projectsTruncated bool
	out.Tasks, tasksTruncated = searchRefRows(out.Tasks, tasksMost, searchRefBudget*3/4)
	out.Workstreams, projectsTruncated = searchRefRows(out.Workstreams, projectsMost, searchRefBudget/4)
	out.Truncated = out.Truncated || tasksTruncated || projectsTruncated
	h.searchRefWrite(w, out)
}

func searchRefRank(name, query string) int {
	if query == "" {
		return 0
	}
	return searchtext.Relevance(name, query)
}

func (h *Handler) searchRefTask(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	id := r.PathValue("tid")
	jobs := map[int]factory.Item{}
	if n, ok := factory.IsJobTask(id); ok {
		item, _, err := passiveReadOf(r).job(n)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			h.failed(w, err)
			return
		}
		member, readErr := h.config.Store.JobWorkstreams()
		if h.failed(w, readErr) {
			return
		}
		if err == nil && h.jobWorkstreamOf(item, member) == ws.ID && h.jobReadable(r, item) {
			jobs[n] = item
		}
		if h.authFailed(w, r) {
			return
		}
	}
	tasks, err := h.searchRefTasks(ws, jobs)
	if h.failed(w, err) {
		return
	}
	t, ok := findTask(tasks, id)
	if !ok {
		h.fail(w, http.StatusNotFound, store.ErrTaskGone.Error())
		return
	}
	t = h.taskForViewer(r, t)
	out := factory.WorkstreamTask{ID: t.ID, WS: t.WS, Title: t.Title, State: t.State, Step: t.Step,
		Due: t.Due, Owner: t.Owner, DoneBy: t.DoneBy, UpdatedAt: t.UpdatedAt, Checklist: t.Checklist}
	if askID := r.URL.Query().Get("ask"); askID != "" {
		if ask, _, found := factory.FindAsk(t, askID); found {
			out.Asks = []factory.TaskAsk{{ID: ask.ID, Title: ask.Title, Decider: ask.Decider, Options: ask.Options}}
		}
	}
	h.searchRefWrite(w, h.taskForClient(r, out))
}

func (h *Handler) searchRefProject(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	out := api.Workstream{WorkstreamSummary: workstreamSummary(ws, workstreamCount{}, v)}
	if out.MyRole != "" {
		ref := r.URL.Query().Get("ref")
		for _, page := range ws.Pages {
			if page.ID == ref {
				page.BodyMD = ""
				out.Pages = append(out.Pages, page)
				break
			}
		}
		for _, decision := range h.decisionsForViewer(r, ws.Decisions) {
			if decision.ID == ref {
				out.Decisions = append(out.Decisions, decision)
				break
			}
		}
	}
	h.searchRefWrite(w, out)
}

func (h *Handler) searchRefFile(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	files, err := h.config.Store.WorkstreamFiles(ws.ID)
	if h.failed(w, err) {
		return
	}
	out := api.WorkstreamFiles{Files: []factory.WorkstreamFile{}}
	file, exists := files[r.URL.Query().Get("ref")]
	if exists && file.DeletedAt == nil {
		if file.CanvasID != "" {
			canvas, found, err := h.config.Store.Canvas(file.CanvasID)
			if h.failed(w, err) {
				return
			}
			// A live canvas can be trashed in its separate store. Do not ask
			// that runtime to start or guess at its state in a passive read.
			if !found || !can(v, h.canvasItem(canvas), acl.VerbView) || h.config.Canvas != nil {
				h.searchRefWrite(w, out)
				return
			}
		}
		for _, page := range ws.Pages {
			if file.Kind == factory.FileDocument && file.PageID == page.ID {
				file.Name = firstNonEmpty(page.Title, file.Name)
				break
			}
		}
		out.Files = append(out.Files, h.fileForClient(r, file))
	}
	h.searchRefWrite(w, out)
}

func (h *Handler) searchRefChat(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	id := r.URL.Query().Get("ref")
	out := api.AgentChatList{}
	if !chatIDPattern.MatchString(id) {
		h.searchRefWrite(w, out)
		return
	}
	me := h.orgActor(r)
	row, found := h.searchRefChatRow(agentSeat{ws.ID, me, id})
	if found {
		out.Chats = append(out.Chats, row)
	} else if !ws.Space {
		resource, exists, err := h.config.Store.Resource("chat", id)
		if h.failed(w, err) {
			return
		}
		if exists && resource.Owner.Kind == factory.ShareToPerson && resource.Parent == workstreamResource(ws).ref && can(v, h.registeredResource(resource, ws).item, acl.VerbView) {
			owner := resource.Owner.ID
			if row, found := h.searchRefChatRow(agentSeat{ws.ID, owner, id}); found {
				out.Others = append(out.Others, api.OtherChat{ID: id, Title: row.Title, State: row.State, LastActivity: row.UpdatedAt, Owner: owner})
			}
		}
	}
	h.searchRefWrite(w, out)
}

func (h *Handler) searchRefChatRow(seat agentSeat) (api.AgentChat, bool) {
	if seat.person == "" {
		return api.AgentChat{}, false
	}
	meta, ok := readChatMeta(h.agentDir(seat))
	if !ok {
		return api.AgentChat{}, false
	}
	row := api.AgentChat{ID: seat.chat, Title: meta.Title, UpdatedAt: meta.UpdatedAt}
	h.agentDesk.mu.Lock()
	if agent := h.agentDesk.agents[seat]; agent != nil {
		row.State = agent.state.State
	}
	h.agentDesk.mu.Unlock()
	return row, true
}

func (h *Handler) searchRefMessage(w http.ResponseWriter, r *http.Request) {
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	person := h.orgActor(r)
	chat, ok := h.chatOf(w, ws, person, r.URL.Query().Get("chat"))
	if !ok {
		return
	}
	seq, err := strconv.Atoi(r.URL.Query().Get("seq"))
	if err != nil || seq < 1 {
		h.fail(w, http.StatusBadRequest, "message sequence is required")
		return
	}
	out := api.WorkstreamAgent{}
	if person == "" {
		h.searchRefWrite(w, out)
		return
	}
	seat := agentSeat{ws.ID, person, chat}
	persona, err := h.chatPersona(ws, seat)
	if h.failed(w, err) {
		return
	}
	var cutoff time.Time
	if persona == nil {
		prefs, err := h.readAfiPreferenceState(ws.ID, person)
		if h.failed(w, err) {
			return
		}
		cutoff = prefs.expireBefore(h.clock())
	}
	path := filepath.Join(h.agentDir(seat), agentEntriesFile)
	h.agentDesk.mu.Lock()
	var entries []api.AgentEntry
	if a := h.agentDesk.agents[seat]; a != nil && a.loaded {
		entries = slices.Clone(a.entries)
	} else if info, err := os.Stat(path); err == nil && info.Size() <= 8<<20 {
		entries, _ = readAgentEntries(path)
	}
	h.agentDesk.mu.Unlock()
	for _, row := range entries {
		if row.Seq != seq {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, row.At)
		if cutoff.IsZero() || err == nil && at.After(cutoff) {
			out.Entries = []api.AgentEntry{{Seq: row.Seq, By: row.By, At: row.At, Text: row.Text, Kind: row.Kind}}
		}
		break
	}
	h.searchRefWrite(w, out)
}

func (h *Handler) searchRefJob(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	item, _, err := passiveReadOf(r).job(id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.failed(w, err)
		return
	}
	visible := err == nil && factory.IsIssueJob(item) && h.repoVisible(r, itemRepo(item)) && h.jobVisible(r, item)
	if h.authFailed(w, r) {
		return
	}
	if !visible {
		h.fail(w, http.StatusNotFound, "job not found")
		return
	}
	job := api.FromItem(item)
	h.searchRefWrite(w, api.Job{Title: job.Title, State: job.State, Repo: job.Repo, StepsDone: job.StepsDone, StepsTotal: job.StepsTotal})
}

func (h *Handler) searchRefLibraryPage(w http.ResponseWriter, r *http.Request) {
	v, ok := h.libraryCaller(w, r)
	if !ok {
		return
	}
	lib, err := h.config.Store.OrgLibrary()
	if h.failed(w, err) {
		return
	}
	lib = lib.Published()
	page, found := lib[r.PathValue("page")]
	if !found {
		h.fail(w, http.StatusNotFound, errLibraryGone.Error())
		return
	}
	h.searchRefWrite(w, h.libraryWire(v, page, false, newLibraryLinks(lib), h.personNames(), h.workstreamsSeenBy(v)))
}
