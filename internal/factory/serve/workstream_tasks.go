package serve

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// ── A WORKSTREAM'S TASKS ───────────────────────────────────────────────────
//
// The routes of api/workstream_tasks.go. The rules are internal/factory's
// workstream_task.go; this file decides who the caller is to them and keeps
// what they change:
//
//   - VIEW READS, EDIT WRITES. Anyone who can see the workstream reads its
//     tasks and threads. Editors add tasks, comment and start groups. Moving
//     tasks and transferring ownership have additional checks. An archived
//     workstream takes no task change.
//   - THE ASK IS THE OWNER'S, and the tick of a person task. With owner
//     Everyone, anyone who edits; the first answer decides.
//   - A JOB OF THE WORKSTREAM IS A TASK, read from the job each time
//     ([factory.JobTask]); the jobs are those [Handler.jobWorkstreamOf]
//     places here (membership, else the go-ahead group), and only those the
//     caller can see. Answering its Ask goes through the job's own answer door.
//
// Every change publishes workstream.changed with part "tasks".

func (h *Handler) workstreamTaskRoutes() {
	h.route("/v1/workstreams/{id}/tasks/{tid}/place-transfer", map[string]http.HandlerFunc{http.MethodPost: h.taskPlaceTransfer})
	h.route("/v1/workstreams/{id}/tasks/{tid}/retry_on_files", map[string]http.HandlerFunc{http.MethodPost: h.retryOnFiles})
	h.route("/v1/workstreams/{id}/tasks/{tid}/retry/estimate", map[string]http.HandlerFunc{http.MethodPost: h.retryEstimate})
	h.route("/v1/workstreams/{id}/tasks/{tid}/retry", map[string]http.HandlerFunc{http.MethodPost: h.retryTask})
	h.route("/v1/workstreams/{id}/tasks/{tid}/restore", map[string]http.HandlerFunc{http.MethodPost: h.restoreWorkstreamTask})
	h.route("/v1/workstreams/{id}/tasks", map[string]http.HandlerFunc{http.MethodGet: h.listWorkstreamTasks, http.MethodPost: h.createWorkstreamTask})
	h.route("/v1/workstreams/{id}/tasks/start_all", map[string]http.HandlerFunc{http.MethodPost: h.startAllWorkstreamTasks})
	h.route("/v1/workstreams/{id}/tasks/{tid}", map[string]http.HandlerFunc{http.MethodGet: h.getWorkstreamTask, http.MethodPatch: h.patchWorkstreamTask, http.MethodDelete: h.deleteWorkstreamTask})
	h.route("/v1/workstreams/{id}/tasks/{tid}/transfer", map[string]http.HandlerFunc{http.MethodPost: h.patchWorkstreamTask})
	h.route("/v1/workstreams/{id}/tasks/{tid}/transition", map[string]http.HandlerFunc{http.MethodPost: h.patchWorkstreamTask})
	h.route("/v1/workstreams/{id}/tasks/{tid}/follow", map[string]http.HandlerFunc{http.MethodPut: h.followWorkstreamTask})
	h.route("/v1/workstreams/{id}/tasks/{tid}/events", map[string]http.HandlerFunc{http.MethodGet: h.workstreamTaskEvents})
	h.route("/v1/workstreams/{id}/tasks/{tid}/answer", map[string]http.HandlerFunc{http.MethodPost: h.answerWorkstreamTask})
	h.route("/v1/workstreams/{id}/tasks/{tid}/comment", map[string]http.HandlerFunc{http.MethodPost: h.commentWorkstreamTask})
	h.route("/v1/workstreams/{id}/tasks/{tid}/comment/estimate", map[string]http.HandlerFunc{http.MethodPost: h.estimateTaskComment})
	h.route("/v1/workstreams/{id}/tasks/{tid}/work", map[string]http.HandlerFunc{http.MethodGet: h.getTaskWork})
	h.route("/v1/workstreams/{id}/tasks/{tid}/work/messages", map[string]http.HandlerFunc{http.MethodPost: h.postTaskSteer})
}

var errTaskAnswered = errors.New("this question was already answered")

// errTaskChangedSince refuses an answer worked out on a task that changed
// before it could be kept.
var errTaskChangedSince = errors.New("this task changed while you answered; read it again, then answer")

// ── who the caller is to the rules ──

func taskActor(v Viewer, ws factory.OrgWorkstream) factory.TaskActor {
	return factory.TaskActor{Handle: v.Handle, Edit: v.canWrite(ws) && ws.ArchivedAt == nil, Comment: v.canComment(ws) && ws.ArchivedAt == nil, Answer: v.canAnswer(ws) && ws.ArchivedAt == nil, Govern: v.canGovern(ws)}
}

// taskBy is who a change is stamped with on the thread: the caller, or Afi
// when the workstream's agent made it for them (the caller's rights are
// still the ones checked).
func (h *Handler) taskBy(r *http.Request, v Viewer) factory.TaskEventBy {
	if call, ok := agentCallOf(r); ok && call.by.Kind != "" {
		return call.by
	}
	// THE NAME IS THE ONE THEY JOINED WITH ("Priya Raman"), never the handle:
	// the thread, the Inbox and Decisions all read it back as written, and a
	// bare "priya" beside full names elsewhere is a machinery word.
	return factory.TaskEventBy{Kind: factory.TaskByPerson, ID: v.Handle, Name: h.personNames()(v.Handle)}
}

// taskDefaultOwner owns work nobody asked for directly: the workstream's
// "Owner of incoming work" (rules.default_owner), a named person or
// Everyone. A workstream that never set its rules gives it to its steward.
func taskDefaultOwner(ws factory.OrgWorkstream) factory.TaskOwner {
	o := ws.RulesOrDefault().DefaultOwner
	if o.Kind == factory.RulesOwnerPerson && o.ID != "" {
		name := o.Name
		if name == "" {
			name = o.ID
		}
		return factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: o.ID, Name: name}
	}
	return factory.TaskOwner{Kind: factory.TaskOwnerEveryone}
}

// taskFallback is who answers for a decider in ws (rules.fallback, after
// rules.fallback_after_hours): an Ask that waits that long goes to them too.
func taskFallback(ws factory.OrgWorkstream) factory.Standin {
	return factory.StandinFor(ws.RulesOrDefault())
}

// fillRead writes what tasks of ws say when they are read and never keep:
// which will ask first under the rule, and who answers for a decider whose
// Ask has waited past the rules' wait.
func (h *Handler) fillRead(ws factory.OrgWorkstream, tasks []factory.WorkstreamTask) {
	rules := ws.RulesOrDefault()
	factory.FillAsksFirst(rules, tasks)
	s := factory.StandinFor(rules)
	name := ""
	if s.ID != "" {
		name = h.personNames()(s.ID)
	}
	factory.FillCoveredBy(s, name, tasks, h.clock())
}

func (h *Handler) newTaskID(prefix string) func() string {
	return func() string {
		id, err := cell.NewID(h.clock())
		if err != nil {
			id = fmt.Sprint(h.clock().UnixNano())
		}
		return prefix + id
	}
}

// ── reading ──

// workstreamJobs are the jobs of ws the caller may see, by number.
func (h *Handler) workstreamJobs(r *http.Request, ws factory.OrgWorkstream) (map[int]factory.Item, error) {
	items, err := h.config.Store.List()
	if err != nil {
		return nil, err
	}
	member, err := h.config.Store.JobWorkstreams()
	if err != nil {
		return nil, err
	}
	sight := h.jobSight(r)
	out := map[int]factory.Item{}
	for _, it := range items {
		if h.jobWorkstreamOf(it, member) != ws.ID || !h.repoVisible(r, itemRepo(it)) || !sight(it) {
			continue
		}
		out[it.ID] = it
	}
	return out, nil
}

// readTasks is every task of ws as the caller sees it: the kept tasks, then
// each job as a task (its overlay applied), oldest first. A job's overlay whose
// job left the workstream is not shown.
func (h *Handler) readTasks(r *http.Request, ws factory.OrgWorkstream) ([]factory.WorkstreamTask, error) {
	jobs, err := h.workstreamJobs(r, ws)
	if err != nil {
		return nil, err
	}
	out, err := h.readTasksWith(ws, jobs)
	if err != nil {
		return nil, err
	}
	h.fillRuns(ws.ID, out)
	h.fillStarts(out)
	return out, nil
}

// jobsByWorkstream reads the floor once for a reader walking several projects.
// Only repositories in the requested projects are checked because a check
// can expire a credential or report a rate limit on the request.
func (h *Handler) jobsByWorkstream(r *http.Request, scope []factory.OrgWorkstream) (map[string]map[int]factory.Item, error) {
	if len(scope) == 0 {
		return nil, nil
	}
	items, err := h.config.Store.List()
	if err != nil {
		return nil, err
	}
	member, err := h.config.Store.JobWorkstreams()
	if err != nil {
		return nil, err
	}
	grouped := make(map[string][]int, len(scope))
	for _, ws := range scope {
		grouped[ws.ID] = nil
	}
	for i := range items {
		ws := h.jobWorkstreamOf(items[i], member)
		if _, included := grouped[ws]; included {
			grouped[ws] = append(grouped[ws], i)
		}
	}
	sight := h.jobSightWith(r, member)
	auth, _ := r.Context().Value(authErrorKey{}).(*authErrorState)
	repos := map[string]bool{}
	out := make(map[string]map[int]factory.Item, len(scope))
	for _, ws := range scope {
		for _, i := range grouped[ws.ID] {
			it := items[i]
			repo := itemRepo(it)
			visible, known := repos[repo]
			// A later probe can end this sign-in. In that case the current
			// credential decides whether even a previously allowed repo is visible.
			if !known || auth != nil && auth.err != nil {
				visible = h.repoVisible(r, repo)
				repos[repo] = visible
			}
			if !visible || !sight(it) {
				continue
			}
			if out[ws.ID] == nil {
				out[ws.ID] = map[int]factory.Item{}
			}
			out[ws.ID][it.ID] = it
		}
	}
	return out, nil
}

// readTasksWith projects the kept rows with jobs already read. It leaves run
// facts to the caller so glance can load leases across all its projects.
func (h *Handler) readTasksWith(ws factory.OrgWorkstream, jobs map[int]factory.Item) ([]factory.WorkstreamTask, error) {
	if jobs == nil {
		jobs = map[int]factory.Item{}
	}
	hidden, err := h.config.Store.HiddenTaskIDs(ws.ID)
	if err != nil {
		return nil, err
	}
	kept, err := h.config.Store.WorkstreamTasks(ws.ID)
	if err != nil {
		return nil, err
	}
	out := overlayTaskRows(ws, kept, jobs, hidden)
	for i := range out {
		t := &out[i]
		var usd float64
		if n, ok := factory.IsJobTask(t.ID); ok {
			usd = factory.JobLifetimeSpent(jobs[n])
		} else {
			key := taskRunKey{ws.ID, t.ID}
			h.agentDesk.mu.Lock()
			usd = h.readTaskSpend(key)
			h.agentDesk.mu.Unlock()
		}
		if usd > 0 && !math.IsInf(usd, 0) {
			t.SpendUSD = &usd
		}
		t.Repo = ""
		if n := taskJob(*t); n > 0 {
			if job, ok := jobs[n]; ok {
				t.Repo = factory.RepoOf(job)
			}
		}
	}

	slices.SortStableFunc(out, func(a, b factory.WorkstreamTask) int { return strings.Compare(a.CreatedAt, b.CreatedAt) })
	nameTasks(h.personNames(), out)
	return out, nil
}

func overlayTaskRows(ws factory.OrgWorkstream, kept []factory.WorkstreamTask, jobs map[int]factory.Item, hidden map[string]bool) []factory.WorkstreamTask {
	overlays := map[int]*factory.WorkstreamTask{}
	out := make([]factory.WorkstreamTask, 0, len(kept)+len(jobs))
	for i := range kept {
		if n, ok := factory.IsJobTask(kept[i].ID); ok {
			overlays[n] = &kept[i]
			continue
		}
		out = append(out, kept[i])
	}
	numbers := make([]int, 0, len(jobs))
	for n := range jobs {
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)
	owner := taskDefaultOwner(ws)
	for _, n := range numbers {
		if _, gone := hidden[factory.TaskJobPrefix+fmt.Sprint(n)]; gone {
			continue
		}
		out = append(out, factory.JobTask(jobs[n], ws.ID, overlays[n], owner))
	}
	return out
}

func findTask(all []factory.WorkstreamTask, id string) (factory.WorkstreamTask, bool) {
	i := slices.IndexFunc(all, func(t factory.WorkstreamTask) bool { return t.ID == id })
	if i < 0 {
		return factory.WorkstreamTask{}, false
	}
	return all[i], true
}

func (h *Handler) listWorkstreamTasks(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	all, err := h.readTasks(r, ws)
	if h.failed(w, err) {
		return
	}
	h.fillForYou(ws, v, all)
	h.fillRead(ws, all)
	out := api.WorkstreamTasks{Tasks: h.tasksForClient(r, all)}
	if r.URL.Query().Get("activity") == "1" && len(all) > 0 {
		events, err := h.config.Store.LatestWorkstreamTaskEvents(ws.ID)
		if h.failed(w, err) {
			return
		}
		out.Activity = make(map[string]api.TaskActivity)
		for _, task := range all {
			if event, ok := events[task.ID]; ok {
				out.Activity[task.ID] = api.TaskActivity{At: event.At, By: event.By, Kind: event.Kind}
			}
		}
	}
	h.write(w, http.StatusOK, out)
}

// oneTask is the workstream and the task the path names, with every task of
// the workstream, when the caller can see them; otherwise the refusal is
// written.
func (h *Handler) oneTask(w http.ResponseWriter, r *http.Request) (factory.OrgWorkstream, Viewer, factory.WorkstreamTask, []factory.WorkstreamTask, bool) {
	ws, v, ok := h.findWorkstream(w, r)
	if !ok {
		return ws, v, factory.WorkstreamTask{}, nil, false
	}
	all, err := h.readTasks(r, ws)
	if h.failed(w, err) {
		return ws, v, factory.WorkstreamTask{}, nil, false
	}
	t, found := findTask(all, r.PathValue("tid"))
	if !found {
		h.fail(w, http.StatusNotFound, store.ErrTaskGone.Error())
		return ws, v, t, nil, false
	}
	return ws, v, t, all, true
}

func (h *Handler) getWorkstreamTask(w http.ResponseWriter, r *http.Request) {
	if ws, v, t, all, ok := h.oneTask(w, r); ok {
		t.Subtasks = factory.SubtasksOf(t.ID, all)
		one := []factory.WorkstreamTask{t}
		h.fillForYou(ws, v, one)
		h.fillRead(ws, one)
		h.write(w, http.StatusOK, h.taskForClient(r, one[0]))
	}
}

// workstreamTaskEvents is a task's thread. With ?seen=1 (a person opened the
// task on a screen) it also marks the thread read for the caller, so its
// comments leave their Inbox's "Comments for you". An agent reading the
// thread never sends it, and so never reads a comment for the person.
func (h *Handler) workstreamTaskEvents(w http.ResponseWriter, r *http.Request) {
	ws, v, t, _, ok := h.oneTask(w, r)
	if !ok {
		return
	}
	events, err := h.config.Store.WorkstreamTaskEvents(ws.ID, t.ID)
	if h.failed(w, err) {
		return
	}
	if r.URL.Query().Get("seen") == "1" {
		h.markRead(ws, v, t.ID)
	}
	h.write(w, http.StatusOK, api.WorkstreamTaskEvents{Events: h.taskEventsForClient(r, events)})
}

// ── writing ──

// taskRefused writes the refusal a task change ended with.
func (h *Handler) taskRefused(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrTaskStale):
		h.fail(w, http.StatusPreconditionFailed, err.Error())
	case errors.Is(err, store.ErrTaskGone):
		h.fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errBotRun):
		h.fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errTaskAnswered), errors.Is(err, errTaskChangedSince), errors.Is(err, factory.ErrTaskNoAsk), errors.Is(err, factory.ErrTaskOfferGone),
		errors.Is(err, factory.ErrTaskUndoOver), errors.Is(err, errTaskDeleteUndoOver), errors.Is(err, factory.ErrTaskFactoryState), wakeRefused(err):
		h.fail(w, http.StatusConflict, err.Error())
	case errors.As(err, new(factory.TaskInvalid)):
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
	case errors.As(err, new(factory.TaskRefused)):
		h.fail(w, http.StatusForbidden, err.Error())
	default:
		return h.workstreamRefused(w, err)
	}
	return true
}

// keepTask keeps a changed task: a kept task under its rev, a job's task as
// its overlay (under the overlay's rev, 0 for its first).
func keepTask(tw store.TaskWrite, t factory.WorkstreamTask, readRev int) error {
	if _, job := factory.IsJobTask(t.ID); job {
		return tw.Put(factory.JobOverlay(t), readRev)
	}
	return tw.Put(t, readRev)
}

func (h *Handler) publishTasks(ws factory.OrgWorkstream, by string, tasks ...factory.WorkstreamTask) {
	for _, t := range tasks {
		h.publishWorkstreamPart(ws, api.PartTasks, t.ID, by, t.Rev, false)
		h.publishTaskRequestSource(ws.ID, by, t)
	}
}

// A request's sender hears its row change without receiving the destination's other work.
func (h *Handler) publishTaskRequestSource(wsID, by string, t factory.WorkstreamTask) {
	if t.CameFrom.WS != "" && t.CameFrom.WS != wsID {
		if source, ok, err := h.config.Store.Workstream(t.CameFrom.WS); err == nil && ok && source.ArchivedAt == nil {
			h.publishWorkstreamPart(source, api.PartTasks, "", by, 0, false)
		}
	}
}

func (h *Handler) createWorkstreamTask(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	if ws.Space {
		h.fail(w, http.StatusUnprocessableEntity, errSpaceNoTasks.Error())
		return
	}
	var body api.TaskCreate
	if !h.decode(w, r, &body, false) {
		return
	}
	desk, ok := h.deskAfiTurn(w, r, body.AfiTurnRef, wordsClaimAfi(body.WordsBy))
	if !ok {
		return
	}
	if body.DoneBy.Kind == factory.TaskByFactory {
		h.fail(w, http.StatusUnprocessableEntity, "a Factory task is its job: add the job to the workstream instead")
		return
	}
	if h.taskRefused(w, factory.ClientCameFrom(body.CameFrom)) {
		return
	}
	if body.DoneBy.Kind == factory.TaskByAgent || body.DoneBy.Kind == factory.TaskByCrew {
		d, err := h.checkDoer(ws, body.DoneBy)
		if h.taskRefused(w, err) {
			return
		}
		body.DoneBy = d
	}
	now := h.clock().UTC()
	var made factory.WorkstreamTask
	woke := false
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) {
		return
	}
	err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		all, err := readTasksIn(tw, ws, jobs)
		if err != nil {
			return err
		}
		if store.CountWorkstreamTasks(all) >= factory.TasksMost {
			return factory.TaskInvalid(fmt.Sprintf("a workstream keeps at most %d tasks", factory.TasksMost))
		}
		made, err = factory.NewTask(ws.ID, h.newTaskID("tk_")(), body, factory.PersonRef{ID: v.Handle, Name: h.personNames()(v.Handle)}, taskDefaultOwner(ws), all, now)
		if err != nil {
			return err
		}
		// Who wrote its words: a person, or an agent through its door, or
		// (by its own word, which only lowers trust) a desk's Afi.
		factory.StampWords(&made, factory.WordsAuthor(wordsKind(r), body.WordsBy))
		// A subtask's starting request is its parent's words (SubtaskStart):
		// never more trusted than whoever wrote them there, its title and its
		// brief's deliverable included (factory.SubtaskStartBy).
		if p, ok := findTask(all, made.Parent); ok && made.Parent != "" && strings.TrimSpace(body.Request) == "" && made.Request != "" {
			made.RequestBy = factory.LessTrusted(made.RequestBy, factory.SubtaskStartBy(p))
		}
		if made.State != factory.TaskRunning {
			if err := tw.Put(made, 0); err != nil {
				return err
			}
			if call, ok := afiCallOf(r); ok && call.agent == "afi" && call.turn != "" {
				return tw.RecordTurnTask(made, v.Handle, call.chat, call.turn, now.Add(taskDeleteUndo))
			}
			if desk != nil {
				return tw.RecordTurnTask(made, v.Handle, desk.chat, desk.turn, now.Add(taskDeleteUndo))
			}
			return nil
		}
		// A TASK MADE RUNNING IS STARTED, BY THE SAME DOOR AS START. It is
		// kept up next and then started in the same write, so its doer is
		// woken and its thread says who started it; a start the doer cannot
		// take keeps nothing and says why. It used to be kept as running with
		// nothing behind it, until it failed as stopped reporting back
		// (blackmac fill v2).
		made.State = factory.TaskUpNext
		if err := tw.Put(made, 0); err != nil {
			return err
		}
		running := factory.TaskRunning
		out, err := factory.ApplyPatch(made, factory.TaskPatch{State: &running}, taskActor(v, ws), h.taskBy(r, v), append(slices.Clone(all), made), h.newTaskID("te_"), now)
		if err != nil {
			return err
		}
		if err := keepTask(tw, out.Task, made.Rev); err != nil {
			return err
		}
		if err := tw.Append(ws.ID, out.Events...); err != nil {
			return err
		}
		made, woke = out.Task, true
		return h.wakeRequestedTaskDoer(r, ws, made, v.Handle)
	})
	if woke && err != nil && !wakeRefused(err) {
		// The write failed after the doer took the task: nothing says it is
		// running, so nothing may be.
		h.stopTaskTurn(ws.ID, made.ID)
	}
	if h.taskRefused(w, err) {
		return
	}
	h.recordWorkstream(r, ws.ID, "added task", made.ID)
	h.publishTasks(ws, h.orgActor(r), made)
	h.write(w, http.StatusCreated, h.taskForClient(r, nameTask(h.personNames(), made)))
}

// readTasksIn is readTasks with the kept tasks read inside a write. jobs are
// read BEFORE the write begins ([Handler.workstreamJobs]): the database has
// one connection, and a read of job membership inside the write's transaction
// would wait on that transaction for ever.
func readTasksIn(tw store.TaskWrite, ws factory.OrgWorkstream, jobs map[int]factory.Item) ([]factory.WorkstreamTask, error) {
	hidden, err := tw.HiddenTaskIDs(ws.ID)
	if err != nil {
		return nil, err
	}
	kept, err := tw.Tasks(ws.ID)
	if err != nil {
		return nil, err
	}
	out := []factory.WorkstreamTask{}
	overlays := map[int]*factory.WorkstreamTask{}
	for i := range kept {
		if n, ok := factory.IsJobTask(kept[i].ID); ok {
			overlays[n] = &kept[i]
			continue
		}
		out = append(out, kept[i])
	}
	for n, it := range jobs {
		if _, gone := hidden[factory.TaskJobPrefix+fmt.Sprint(n)]; gone {
			continue
		}
		out = append(out, factory.JobTask(it, ws.ID, overlays[n], taskDefaultOwner(ws)))
	}
	return out, nil
}

// decodeTaskPatch reads a PATCH body, telling a null (clear) from an absent
// field.
func (h *Handler) decodeTaskPatch(w http.ResponseWriter, r *http.Request) (factory.TaskPatch, bool) {
	if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/transfer") {
		var body api.TaskTransfer
		if !h.decode(w, r, &body, false) {
			return factory.TaskPatch{}, false
		}
		return factory.TaskPatch{Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: body.OwnerID}}, true
	}

	if r.Method == http.MethodPost {
		var body api.TaskTransition
		if !h.decode(w, r, &body, false) {
			return factory.TaskPatch{}, false
		}
		if body.State != factory.TaskWontDo {
			h.taskRefused(w, factory.TaskInvalid("transition requires state wont_do"))
			return factory.TaskPatch{}, false
		}
		return factory.TaskPatch{State: &body.State, StateReason: &body.Reason}, true
	}

	var raw map[string]json.RawMessage
	if !h.decode(w, r, &raw, false) {
		return factory.TaskPatch{}, false
	}
	var p factory.TaskPatch
	data, _ := json.Marshal(raw)
	if err := json.Unmarshal(data, &p); err != nil {
		h.fail(w, http.StatusUnprocessableEntity, "this task change cannot be read: "+err.Error())
		return p, false
	}
	// Assign may move a person's unstarted work along with ownership. The
	// old task is checked with the revision and permissions below.
	assigning := p.Owner != nil && p.DoneBy != nil && len(raw) == 2 &&
		p.Owner.Kind == factory.TaskOwnerPerson && p.DoneBy.Kind == factory.TaskByPerson &&
		factory.NormalizeHandle(p.Owner.ID) == factory.NormalizeHandle(p.DoneBy.ID)
	if p.Owner != nil && len(raw) != 1 && !assigning {
		h.taskRefused(w, factory.TaskInvalid("transfer ownership in a separate task change"))
		return p, false
	}
	isNull := func(k string) bool { v, ok := raw[k]; return ok && string(v) == "null" }
	p.ClearGroup, p.ClearAsk = isNull("group"), isNull("ask")
	return p, true
}

func (h *Handler) patchWorkstreamTask(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	rev, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	p, ok := h.decodeTaskPatch(w, r)
	if !ok {
		return
	}
	if p.DoneBy != nil {
		// Change who does it names someone the workstream has: a person in
		// it, or an agent on its list (workstream_task_doers.go).
		d, err := h.checkDoer(ws, *p.DoneBy)
		if h.taskRefused(w, err) {
			return
		}
		p.DoneBy = &d
	}
	if p.Ask != nil && p.Ask.Decider != nil && p.Ask.Decider.ID != "" {
		// An Ask that names its decider goes to them (factory.ApplyPatch),
		// so they are checked the way add_ask's are.
		d, err := h.checkDecider(ws, *p.Ask.Decider)
		if h.taskRefused(w, err) {
			return
		}
		ask := *p.Ask
		ask.Decider = &d
		p.Ask = &ask
	}
	if refused := h.askFilesRefused(ws, p.Ask, p.AddAsk); refused != nil {
		h.taskRefused(w, refused)
		return
	}
	if p.AddAsk != nil && p.AddAsk.Decider != nil {
		// An Ask names ONE decider in the workstream (workstream_task_asks.go).
		d, err := h.checkDecider(ws, *p.AddAsk.Decider)
		if h.taskRefused(w, err) {
			return
		}
		ask := *p.AddAsk
		ask.Decider = &d
		p.AddAsk = &ask
	}
	if p.AskHand != nil {
		// Hand to someone else names one person in the workstream, by the
		// same check as raising an Ask (workstream_task_asks.go).
		d, err := h.checkDecider(ws, p.AskHand.To)
		if h.taskRefused(w, err) {
			return
		}
		hand := *p.AskHand
		hand.To = d
		p.AskHand = &hand
	}
	var target factory.OrgWorkstream
	if p.MoveTo != "" && p.MoveTo != ws.ID {
		other, found, err := h.config.Store.Workstream(p.MoveTo)
		if h.failed(w, err) {
			return
		}
		if !found || !v.canSee(other) {
			h.fail(w, http.StatusNotFound, errWorkstreamGone.Error())
			return
		}
		if !v.canWrite(other) || other.ArchivedAt != nil {
			h.fail(w, http.StatusForbidden, "moving a task needs edit on the workstream it moves to")
			return
		}
		target = other
	}
	tid := r.PathValue("tid")
	if n, job := factory.IsJobTask(tid); job && target.ID != "" {
		// A Factory task moves with its job: the job joins the other
		// workstream by the one door that does that, and its overlay follows.
		if _, err := h.joinWorkstreamJob(r, target, v, n); h.partRefused(w, err) {
			return
		}
		_ = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error { return tw.Move(ws.ID, target.ID, tid) })
		h.publishTasks(ws, h.orgActor(r), factory.WorkstreamTask{ID: tid})
		r2 := r.Clone(r.Context())
		r2.SetPathValue("id", target.ID)
		_, _, t, _, ok := h.oneTask(w, r2)
		if ok {
			h.write(w, http.StatusOK, h.taskForClient(r, t))
		}
		return
	}
	now := h.clock().UTC()
	actor, by := taskActor(v, ws), h.taskBy(r, v)
	var out factory.TaskChange
	wake := false
	_, byAgent := agentCallOf(r)
	afi, byAfi := afiCallOf(r)
	var rewaited, autoStarted []factory.WorkstreamTask
	wasRunning := false
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) {
		return
	}
	// Whether this project reviews Afi's work is the server's to say
	// (factory.ReviewsAgentWork): where it does, only the task's owner marks
	// Afi's work done (factory.ErrReviewedDone).
	people, targetPeople := 0, 0
	if (p.State != nil && *p.State == factory.TaskDone) || p.DoneBy != nil || target.ID != "" {
		people = len(h.wsPeopleNames(ws))
	}
	if target.ID != "" {
		targetPeople = len(h.wsPeopleNames(target))
	}
	err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		all, err := readTasksIn(tw, ws, jobs)
		if err != nil {
			return err
		}
		t, found := findTask(all, tid)
		if !found {
			return store.ErrTaskGone
		}
		if t.Rev != rev {
			return store.ErrTaskStale
		}
		p.Reviewed = ((p.State != nil && *p.State == factory.TaskDone) || p.DoneBy != nil) && factory.ReviewsAgentWork(t, ws.RulesOrDefault(), people)
		// Check the stored questions, including any hidden from this agent.
		if byAgent && factory.BypassesPendingDecision(t, p) {
			return factory.TaskRefused("wait for the pending decision before changing this task's state or replacing its question")
		}
		if t.RetryActive && p.State != nil && *p.State == factory.TaskRunning && !byAfi {
			return errTaskBusy
		}
		if target.ID != "" && !factory.MayStop(t, actor) {
			return factory.ErrTaskNotStopper
		}
		if p.Owner != nil {
			fresh, found, err := h.config.Store.Workstream(ws.ID)
			if err != nil {
				return err
			}
			if !found {
				return store.ErrTaskGone
			}
			v.acc = h.access()
			if fresh.ArchivedAt != nil || !v.canWrite(fresh) {
				return factory.ErrTaskNotOwner
			}
			if err := h.checkTaskTransfer(r, fresh, v, t, p.Owner); err != nil {
				return err
			}
			if p.DoneBy != nil && (t.State != factory.TaskUpNext || t.Owner.Kind != factory.TaskOwnerPerson ||
				t.DoneBy.Kind != factory.TaskByPerson || factory.NormalizeHandle(t.DoneBy.ID) != factory.NormalizeHandle(t.Owner.ID)) {
				return factory.TaskRefused("only an assignee's unstarted work can move with ownership")
			}
		}

		out, err = factory.ApplyPatch(t, p, actor, by, all, h.newTaskID("te_"), now)
		if err != nil {
			return err
		}
		if target.ID != "" {
			// A move does not take Afi's work out of review by the task's
			// owner (factory.CheckMoveTo): a task in review stays, and anyone
			// but its owner moves it only where it is reviewed as it was.
			if factory.InReview(t) {
				return factory.TaskRefused(factory.ErrInReview)
			}
			if err := factory.CheckMoveTo(out.Task, v.Handle,
				factory.ReviewPlace{Rules: ws.RulesOrDefault(), People: people, OwnerEdits: true},
				factory.ReviewPlace{Rules: target.RulesOrDefault(), People: targetPeople, OwnerEdits: h.ownerEdits(out.Task.Owner, target)}); err != nil {
				return err
			}
		}
		// A person who marks their task done without a hand-off hands on
		// what they said on it (factory.HandoffFromComments, walkthrough
		// #74): a reviewer's verdict reaches the task waiting on the review.
		// Each done says it again, so a task reopened and finished again
		// hands on what was said since (review of PR 3170); a hand-off
		// someone wrote is kept (factory.CommentHandoff).
		if t.State != factory.TaskDone && out.Task.State == factory.TaskDone && p.Handoff == nil &&
			(strings.TrimSpace(out.Task.Handoff) == "" || factory.CommentHandoff(out.Task.Handoff)) {
			thread, err := tw.Events(ws.ID, tid)
			if err != nil {
				return err
			}
			out.Task.Handoff = factory.HandoffFromComments(out.Task, thread)
		}
		wasRunning = t.State == factory.TaskRunning
		// A person's start wakes the doer before the task may say running
		// (workstream_task_wake.go); the agent's own "running" is its run.
		wake = !byAfi && target.ID == "" && t.State != factory.TaskRunning && out.Task.State == factory.TaskRunning
		// START ON A TASK THAT SAYS RUNNING WITH NOTHING BEHIND IT STARTS IT
		// AGAIN (live2 WL: it answered 200 and did nothing, and only Stop then
		// Start recovered it). A run that is going is left alone.
		if !byAfi && target.ID == "" && p.State != nil && *p.State == factory.TaskRunning && t.State == factory.TaskRunning &&
			t.DoneBy.Kind == factory.TaskByAfi && !h.taskTurnRunning(ws.ID, tid) && !h.chatTurnWorking(ws.ID, tid) {
			wake = true
			out.Events = append(out.Events, factory.WorkstreamTaskEvent{ID: h.newTaskID("te_")(), Task: tid, At: out.Task.UpdatedAt, By: by,
				Kind: factory.TaskEventState, Text: "Started again by " + by.Name + ": nothing was working on it"})
		}
		if err := keepTask(tw, out.Task, rev); err != nil {
			return err
		}
		if byAfi && afi.firstRunTask == tid && t.DoneBy.Kind == factory.TaskByAfi &&
			t.State == factory.TaskRunning && t.Ask == nil && out.Task.Ask != nil && p.Ask != nil {
			if err := tw.ObserveTaskAsk(out.Task, now); err != nil {
				return err
			}
		}
		// What waited on a reopened task waits again (factory.WaitAgain), and
		// its thread says why.
		for _, o := range out.Rewait {
			if again, changed := factory.WaitAgain(o, out.Task.UpdatedAt); changed {
				if err := keepTask(tw, again, o.Rev); err != nil {
					return err
				}
				rewaited = append(rewaited, again)
			}
			out.Events = append(out.Events, factory.WorkstreamTaskEvent{
				ID: h.newTaskID("te_")(), Task: o.ID, At: out.Task.UpdatedAt, By: by, Kind: factory.TaskEventState,
				Text: "Waiting again: " + rewaitOn(out, o.ID) + " was reopened",
			})
		}
		// A released task starts by itself where its rule says so and Afi can
		// take it (workstream_task_autostart.go); the rest stay up next, and
		// their thread says they can start.
		if len(out.Released) > 0 {
			after := slices.Clone(all)
			if i := slices.IndexFunc(after, func(o factory.WorkstreamTask) bool { return o.ID == out.Task.ID }); i >= 0 {
				after[i] = out.Task
			}
			started, lines, err := h.startReleased(tw, ws, out.Task, out.Released, after, by, v.Handle, h.newTaskID("te_"))
			autoStarted = started
			if err != nil {
				return err
			}
			out.Events = append(out.Events, lines...)
		}
		if target.ID != "" {
			// A move takes the task and its thread; what waited on it here
			// stops waiting, and what it waited on stays behind.
			for _, other := range all {
				if other.ID == t.ID || !slices.Contains(other.WaitingOn, t.ID) {
					continue
				}
				other.WaitingOn = slices.DeleteFunc(slices.Clone(other.WaitingOn), func(id string) bool { return id == t.ID })
				prev := other.Rev
				other.Rev++
				if err := keepTask(tw, other, prev); err != nil {
					return err
				}
			}
			if err := tw.Move(ws.ID, target.ID, t.ID); err != nil {
				return err
			}
			moved := out.Task
			moved.WS, moved.WaitingOn = target.ID, []string{}
			if err := tw.Put(moved, 0); err != nil {
				return err
			}
			out.Task = moved
			out.Events = append(out.Events, factory.WorkstreamTaskEvent{
				ID: h.newTaskID("te_")(), Task: t.ID, At: moved.UpdatedAt, By: by, Kind: factory.TaskEventMoved, Text: "Moved from " + ws.Name,
			})
			return tw.Append(target.ID, out.Events...)
		}
		if err := tw.Append(ws.ID, out.Events...); err != nil {
			return err
		}
		if out.Task.Owner != t.Owner {
			// HANDING A TASK OVER KEEPS ITS HANDER IN VIEW (usability walkthrough
			// 2026-12-19, #36): whoever handed it, and the person who owned it,
			// follow it from here, so its news still reaches them.
			for _, who := range handedFollowers(t.Owner, out.Task.Owner, by) {
				if err := tw.Follow(ws.ID, tid, who, now); err != nil {
					return err
				}
			}
		}
		if wake {
			// Last, with the write still open: a doer that cannot take the
			// task leaves nothing kept, and the run's own first write waits
			// for this one.
			return h.wakeRequestedTaskDoer(r, ws, out.Task, v.Handle)
		}
		return nil
	})
	if wake && err != nil && !wakeRefused(err) {
		// The write failed after Afi took the task: nothing says it is
		// running, so nothing may be.
		h.stopTaskTurn(ws.ID, tid)
	}
	if err != nil {
		// Nothing of the write was kept, so nothing it started may run.
		for _, t := range autoStarted {
			h.stopTaskTurn(ws.ID, t.ID)
		}
		autoStarted = nil
	}
	if h.taskRefused(w, err) {
		return
	}
	if !byAgent && out.Task.State != factory.TaskRunning {
		// Marked done, stopped or sent back by a person: a run still going on
		// it ends. (The run's own "done" is the run ending by itself.)
		h.stopTaskTurn(ws.ID, tid)
	}
	for _, again := range rewaited {
		// A running task sent back to waiting by a reopen is not worked on
		// any more: its run ends too, or it would say up next while Afi works.
		if again.State != factory.TaskRunning {
			h.stopTaskTurn(ws.ID, again.ID)
		}
	}
	if byAfi && target.ID == "" && out.Task.State == factory.TaskRunning && factory.AgentDoes(out.Task) {
		// A person's conversation that took the task up itself is tied to it
		// at this turn (workstream_task_chat_link.go).
		h.tieTaskToTurn(ws, tid, afi, !wasRunning)
	}
	if len(out.Withdrawn) > 0 {
		// An undone answer takes its decision back with it.
		h.withdrawDecisions(r, ws.ID, v, out.Withdrawn)
	}
	h.recordWorkstream(r, ws.ID, "changed task", tid)
	if len(autoStarted) > 0 {
		h.recordWorkstream(r, ws.ID, "started tasks", tid)
	}
	h.publishTasks(ws, h.orgActor(r), append(append([]factory.WorkstreamTask{out.Task}, out.Released...), rewaited...)...)
	if target.ID != "" {
		h.publishTasks(target, h.orgActor(r), out.Task)
	}
	h.write(w, http.StatusOK, h.taskForClient(r, nameTask(h.personNames(), out.Task)))
}

// handedFollowers is who follows a task whose owner changed from `from` to
// `to` by `by`: the person who handed it and the person who owned it, each
// once, never the new owner (it is theirs) and never an agent.
func handedFollowers(from, to factory.TaskOwner, by factory.TaskEventBy) []string {
	var out []string
	add := func(handle string) {
		handle = factory.NormalizeHandle(handle)
		if handle == "" || slices.Contains(out, handle) ||
			(to.Kind == factory.TaskOwnerPerson && handle == factory.NormalizeHandle(to.ID)) {
			return
		}
		out = append(out, handle)
	}
	if by.Kind == factory.TaskByPerson {
		add(by.ID)
	}
	if from.Kind == factory.TaskOwnerPerson {
		add(from.ID)
	}
	return out
}

// checkTaskTransfer is shared by the transfer route and the legacy owner patch.
func (h *Handler) checkTaskTransfer(r *http.Request, ws factory.OrgWorkstream, v Viewer, t factory.WorkstreamTask, to *factory.TaskOwner) error {
	_, agent := agentCallOf(r)
	_, afi := afiCallOf(r)
	owns := t.Owner.Kind == factory.TaskOwnerEveryone ||
		(t.Owner.Kind == factory.TaskOwnerPerson && factory.NormalizeHandle(t.Owner.ID) == v.Handle)
	// Whoever looks after the workstream (its steward, whoever may change its
	// people and rules, an operator who governs it) may reassign any of its
	// tasks, as they may stop or move them (owner decision, 20 Dec 2026).
	admin := v.canGovern(ws)
	if agent || afi || (!owns && !admin) {
		return factory.ErrTaskNotOwner
	}
	// A task in review is its owner's alone to hand on, and to one person
	// (factory.ReviewOwnerChange): whoever owns the task answers its review.
	if err := factory.ReviewOwnerChange(t, v.Handle, *to); err != nil {
		return err
	}
	if to.Kind == factory.TaskOwnerEveryone && r.Method == http.MethodPatch {
		*to = factory.TaskOwner{Kind: factory.TaskOwnerEveryone}
		return nil
	}
	handle := factory.NormalizeHandle(to.ID)
	if to.Kind != factory.TaskOwnerPerson || handle == "" || factory.InvitedPerson(handle) {
		return factory.TaskInvalid("the new owner must be a joined person")
	}
	name, in := h.wsPeopleNames(ws)[handle]
	if !in || !h.viewerOf(handle).canWrite(ws) {
		return factory.TaskInvalid("the new owner needs edit access to this workstream")
	}
	*to = factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: handle, Name: name}
	return nil
}

func (h *Handler) answerWorkstreamTask(w http.ResponseWriter, r *http.Request) {
	ws, v, t, _, ok := h.oneTask(w, r)
	if !ok {
		return
	}
	var body api.TaskAnswer
	if !h.decode(w, r, &body, false) || !h.phoneTaskFresh(w, r, t, body.Ask) {
		return
	}
	approval, delegated := r.Context().Value(afiAskApprovalKey{}).(afiAskQuote)
	if delegated {
		p, err := h.readAfiPermission(ws.ID, v.Handle, afiAskAnswers)
		if h.failed(w, err) {
			return
		}
		if p.Mode == "never" || p.Rev != approval.policyRev || !afiCanAnswerTask(t, body.Ask) ||
			approval.ws != ws.ID || approval.viewer != v.Handle || approval.task != t.ID || approval.answer != body {
			h.fail(w, http.StatusConflict, errAfiAskApproval.Error())
			return
		}
		if t.Rev != approval.rev {
			h.taskRefused(w, store.ErrTaskStale)
			return
		}
	}
	now := h.clock().UTC()
	actor, by := taskActor(v, ws), h.taskBy(r, v)
	// The rules first, on the task as read: who answers, and what.
	if !isBotCall(r) && !delegated {
		by.Name = h.personNames()(v.Handle)
	}
	change, err := factory.AnswerTask(t, body.Ask, body.Option, body.Text, actor, by, taskFallback(ws), h.newTaskID("te_"), now)
	if h.taskRefused(w, err) {
		return
	}
	if t.RetryActive && change.Task.State == factory.TaskRunning {
		change.Task.RetryActive = false
		change.Task.State = factory.TaskFailed
		change.Task.StateReason = "Answer kept. Approve a new retry estimate to continue."
		change.Events = append(change.Events, factory.WorkstreamTaskEvent{
			ID: h.newTaskID("te_")(), Task: t.ID, At: change.Task.UpdatedAt, By: by,
			Kind: factory.TaskEventState, Text: change.Task.StateReason,
		})
	}
	if len(change.Events) > 0 && change.Events[0].Kind == factory.TaskEventAnswered {
		change.Events[0].Typed = strings.TrimSpace(personTyped(r, body.Text))
	}
	asked, _, _ := factory.FindAsk(t, body.Ask)
	if len(change.Events) > 0 && change.Events[0].Kind == factory.TaskEventAnswered {
		change.Events[0].AskID = asked.ID
	}
	// A run of a standing order kept here: Go starts Afi in this same write,
	// Skip this one and Not right stop the task (workstream_orders.go).
	wake := orderAnswer(&change.Task, asked.ID, body.Option)
	_, ownAsk := factory.IsOwnAsk(t, body.Ask)
	// A PAUSE AT A LIMIT IS ANSWERED BY ITS OWN TWO ANSWERS
	// (workstream_task_limits.go): Keep going starts Afi again inside this
	// write, Stop here stops the task. Neither is a decision of the
	// workstream's.
	limit := isLimitAsk(asked) && t.DoneBy.Kind == factory.TaskByAfi
	if limit && body.Option == limitStopHere {
		change.Task.State, change.Task.StoppedBy = factory.TaskStopped, &factory.PersonRef{ID: v.Handle, Name: by.Name}
		change.Events = append(change.Events, factory.WorkstreamTaskEvent{ID: h.newTaskID("te_")(), Task: t.ID, At: change.Task.UpdatedAt,
			By: by, Kind: factory.TaskEventState, Text: "Stopped by " + by.Name})
	}
	if limit {
		change.Decisions = nil
	}
	// A project that asks its owner at its monthly limit: Keep going from
	// someone who can change it lets paid work go on this month. It is kept
	// in the answer's own write, so an answer refused there keeps none of it
	// (review round 6 of PR 3170).
	approves := limit && body.Option == limitKeepGoing && isProjectCapAsk(asked) && v.Agent == nil && !isBotCall(r)
	var approved *factory.OrgWorkstream
	// A delegated approval covers the answer only. An Afi task can keep
	// that answer and wait for the person to start any paid continuation.
	if delegated && change.Task.DoneBy.Kind == factory.TaskByAfi && change.Task.State == factory.TaskRunning {
		change.Task.State = factory.TaskUpNext
		change.Events = append(change.Events, factory.WorkstreamTaskEvent{ID: h.newTaskID("te_")(), Task: t.ID, At: change.Task.UpdatedAt,
			By: by, Kind: factory.TaskEventState, Text: "Answer saved. Start the task when you are ready for Afi to continue."})
	}
	// AN ANSWER NEVER MARKS RUNNING WHAT NOTHING CAN RUN (test findings
	// 2026-11-23 P0 #2). A server with no model key keeps the answer and
	// leaves Afi's task Up next, saying why, instead of Running with no run
	// behind it until the lease noticed minutes later.
	if _, job := factory.IsJobTask(t.ID); !job && !wake && !limit && change.Task.DoneBy.Kind == factory.TaskByAfi &&
		change.Task.State == factory.TaskRunning && !h.serverAgentServed() {
		change.Task.State = factory.TaskUpNext
		change.Events = append(change.Events, factory.WorkstreamTaskEvent{ID: h.newTaskID("te_")(), Task: t.ID, At: change.Task.UpdatedAt,
			By: by, Kind: factory.TaskEventState, Text: NoRunnerAnsweredLine})
	}
	if n, job := factory.IsJobTask(t.ID); job && ownAsk && !h.answerJob(w, r, n, t, body) {
		return
	}
	// What the task waits on may be a Factory job, which is read from the
	// jobs, not the task file.
	var jobs map[int]factory.Item
	// AN ACCEPTED REVIEW IS A DONE (design note Fix 2): what waited on the
	// task is released in this write, as a person's Mark done releases it,
	// read against the jobs too since a task may wait on one as well.
	accepted := t.State != factory.TaskDone && change.Task.State == factory.TaskDone
	if len(t.WaitingOn) > 0 || accepted {
		if jobs, err = h.workstreamJobs(r, ws); h.failed(w, err) {
			return
		}
	}
	var released, autoStarted []factory.WorkstreamTask
	err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		kept, err := tw.Tasks(ws.ID)
		if err != nil {
			return err
		}
		cur, found := findTask(kept, t.ID)
		if _, job := factory.IsJobTask(t.ID); !job && len(change.Task.WaitingOn) > 0 {
			// The answer is kept and decided; a task whose waits are not done
			// is not started by it (factory.AnsweredWaiting), read against the
			// workstream as it is in this write.
			all, err := readTasksIn(tw, ws, jobs)
			if err != nil {
				return err
			}
			if held, line, ok := factory.AnsweredWaiting(change.Task, factory.UnfinishedWaits(change.Task, all)); ok {
				change.Task, wake = held, false
				change.Events = append(change.Events, factory.WorkstreamTaskEvent{ID: h.newTaskID("te_")(), Task: t.ID, At: held.UpdatedAt, By: by, Kind: factory.TaskEventState, Text: line})
			}
		}
		if _, job := factory.IsJobTask(t.ID); job {
			// The job took the answer; the overlay records who gave it.
			o := factory.JobOverlay(change.Task)
			o.AnsweredBy, o.UpdatedAt = change.Task.AnsweredBy, change.Task.UpdatedAt
			if found {
				o.Rev = cur.Rev + 1
				err = tw.Put(o, cur.Rev)
			} else {
				o.Rev = 1
				err = tw.Put(o, 0)
			}
			if err != nil {
				return err
			}
		} else {
			// THE FIRST ANSWER DECIDES: an Ask somebody answered meanwhile
			// is not answered twice.
			if request, phone := r.Context().Value(phoneDecisionContext{}).(phoneDecisionRequest); phone {
				ask, _, open := factory.FindAsk(cur, asked.ID)
				if !found || !open || orgTaskRevision(cur, ask) != request.Item.Revision {
					return store.ErrTaskStale
				}
			}
			if delegated {
				if cur.Rev != approval.rev {
					return store.ErrTaskStale
				}
				if err := tw.CheckAfiSettingRevision(ws.ID, v.Handle, afiAskAnswers, approval.policyRev); err != nil {
					return err
				}
			}
			if _, _, open := factory.FindAsk(cur, asked.ID); !found || !open {
				return errTaskAnswered
			}
			// THE ANSWER IS MADE ON THE TASK AS READ (review round 5 of PR
			// 3170): kept over a change made since, a hand-off racing an
			// Accept was lost under it. A task changed since is read again.
			if cur.Rev != t.Rev {
				return errTaskChangedSince
			}
			if err := tw.Put(change.Task, cur.Rev); err != nil {
				return err
			}
			if approves {
				// Before the run starts in this write: the run reads the
				// limit only once this write is kept.
				saved, changed, err := tw.ApprovePastLimit(ws.ID, now.Format(scopeMonth), v.canWrite)
				if err != nil {
					return err
				}
				if changed {
					approved = &saved
				}
			}
			if accepted {
				all, err := readTasksIn(tw, ws, jobs)
				if err != nil {
					return err
				}
				all = slices.Clone(all)
				if i := slices.IndexFunc(all, func(o factory.WorkstreamTask) bool { return o.ID == change.Task.ID }); i >= 0 {
					all[i] = change.Task
				}
				released = factory.Released(t.ID, all, by, h.newTaskID("te_"), now)
				if len(released) > 0 {
					started, lines, err := h.startReleased(tw, ws, change.Task, released, all, by, v.Handle, h.newTaskID("te_"))
					autoStarted = started
					if err != nil {
						return err
					}
					change.Events = append(change.Events, lines...)
				}
			}
		}
		if err := tw.Append(ws.ID, change.Events...); err != nil {
			return err
		}
		if wake {
			// Last, with the write still open: a Go Afi cannot take keeps no
			// answer, so the question stays asked.
			return h.wakeRequestedTaskDoer(r, ws, change.Task, v.Handle)
		}
		if limit && change.Task.State == factory.TaskRunning {
			// Keep going: a new run on the same conversation, with a fresh
			// allowance. A server that cannot run Afi now refuses the answer.
			if isBotCall(r) {
				return errBotRun
			}
			return h.startTaskRunTyped(ws, change.Task, v.Handle, keepGoingWords(change.Task, asked, by.Name, body.Text), personTyped(r, body.Text), 0, true)
		}
		return nil
	})
	if wake && err != nil && !wakeRefused(err) {
		h.stopTaskTurn(ws.ID, t.ID)
	}
	if err != nil {
		// Nothing of the write was kept, so nothing it started may run.
		for _, s := range autoStarted {
			h.stopTaskTurn(ws.ID, s.ID)
		}
		released = nil
	}
	if h.taskRefused(w, err) {
		return
	}
	if approved != nil {
		h.recordWorkstream(r, ws.ID, "set monthly spending cap", "let paid work go past the limit this month")
		_ = h.publishWorkstreamPart(*approved, api.PartSpend, "", h.orgActor(r), approved.Rev, false)
	}
	h.recordWorkstream(r, ws.ID, "answered task", t.ID)
	h.keepDecisions(r, ws.ID, v, change.Decisions)
	_, _, fresh, _, ok := h.oneTask(httptest.NewRecorder(), r)
	if !ok {
		fresh = change.Task
	}
	h.publishTasks(ws, h.orgActor(r), append([]factory.WorkstreamTask{fresh}, released...)...)
	if _, job := factory.IsJobTask(t.ID); !job && change.Task.DoneBy.Kind == factory.TaskByAfi && change.Task.State == factory.TaskRunning {
		// The last Ask is answered: Afi goes on with the answer in hand.
		h.resumeTaskRun(ws, change.Task, v.Handle, answeredWords(change.Task, asked, answerLine(asked, body), by.Name), personTyped(r, body.Text))
	}
	h.write(w, http.StatusOK, h.taskForClient(r, fresh))
}

// wordsByBot is the writer kind of words a bot sent: never a person's.
const wordsByBot = "bot"

// wordsKind is who wrote words r carries, as a kind of writer: a person
// calling with their own token, else the agent or bot calling through its
// door. A person's client may still carry Afi's words; it says so with
// words_by (factory.WordsAuthor), and the terminal door's codeaf task is taken
// as the person's own.
func wordsKind(r *http.Request) string {
	call, ok := agentCallOf(r)
	switch {
	case !ok:
		return factory.TaskByPerson
	case call.bot != "" || call.by.Kind == "" || call.by.Kind == factory.TaskByPerson:
		return wordsByBot
	}
	return call.by.Kind
}

// personTyped is text a person typed into a request, "" when the request came
// from an agent or a bot: an agent's own call writes words the model chose.
func personTyped(r *http.Request, text string) string {
	if _, ok := agentCallOf(r); ok {
		return ""
	}
	return text
}

// answerLine is the answer in the words the person chose: the option's label,
// then anything they wrote.
func answerLine(ask factory.TaskAsk, body api.TaskAnswer) string {
	var parts []string
	for _, o := range ask.Options {
		if o.ID == body.Option {
			parts = append(parts, o.Label)
		}
	}
	if s := strings.TrimSpace(body.Text); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, " · ")
}

// answerJob answers job n through its own door (POST /v1/jobs/{n}/answer),
// under the job's own rules; a refusal there is written and ok is false.
func (h *Handler) answerJob(w http.ResponseWriter, r *http.Request, n int, t factory.WorkstreamTask, body api.TaskAnswer) bool {
	words := strings.TrimSpace(body.Text)
	yes := true
	switch body.Option {
	case "yes", "":
	case "no":
		yes = false
	default:
		words = strings.TrimSpace(strings.Join([]string{body.Option, words}, " "))
	}
	data, _ := json.Marshal(map[string]any{"yes": yes, "words": words})
	r2 := r.Clone(r.Context())
	r2.Method, r2.URL.Path, r2.RequestURI = http.MethodPost, fmt.Sprintf("/v1/jobs/%d/answer", n), ""
	r2.Body, r2.ContentLength = io.NopCloser(bytes.NewReader(data)), int64(len(data))
	r2.Header = r.Header.Clone()
	r2.Header.Del("If-Match")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r2)
	if rec.Code >= 300 {
		for k, vs := range rec.Header() {
			w.Header()[k] = vs
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
		return false
	}
	return true
}

func (h *Handler) commentWorkstreamTask(w http.ResponseWriter, r *http.Request) {
	// A PLAIN COMMENT NEEDS THE COMMENT VERB, NOT EDIT (owner, 2026-11-26: "Can
	// comment" could not comment). The body is read first to know which it is;
	// every other kind of note, an answer to an offer, and a comment that
	// starts a named agent's paid turn still need Edit.
	var body api.TaskComment
	if !h.decode(w, r, &body, false) {
		return
	}
	agentTurn := body.AgentChat != "" || body.Model != "" || body.Approval != ""
	plain := body.Offer == nil && !agentTurn && (body.Kind == "" || body.Kind == factory.TaskEventComment)
	var ws factory.OrgWorkstream
	var v wsViewer
	var ok bool
	if plain {
		ws, v, ok = h.commentablePart(w, r)
	} else {
		ws, v, ok = h.writablePart(w, r)
	}
	if !ok {
		return
	}
	// Someone with Comment alone may add words, never change the task itself.
	commentOnly := plain && !v.canWrite(ws)
	now := h.clock().UTC()
	actor, by := taskActor(v, ws), h.taskBy(r, v)
	if body.Kind == factory.TaskEventOffer || body.Kind == factory.TaskEventRequestNote {
		// An offer is Afi's, and a private request's note is made by the
		// private chat the person is in: the caller's own client writes both,
		// as Afi, for the person it works for.
		if body.Kind == factory.TaskEventOffer {
			by = factory.TaskEventBy{Kind: factory.TaskByAfi, Name: "Afi"}
		}
	}
	tid := r.PathValue("tid")
	var out factory.TaskChange
	var ev factory.WorkstreamTaskEvent
	var people map[string]string
	// took is Afi's "Revise with this" when this write takes it, and asked the
	// comment it hangs under: the words the revision is made with.
	var took, asked *factory.WorkstreamTaskEvent
	if body.Offer == nil && (body.Kind == "" || body.Kind == factory.TaskEventComment) {
		people = h.wsPeopleNames(ws)
	}
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) {
		return
	}
	var turn commentTurn
	var words string
	var usd float64
	if agentTurn {
		if turn, ok = h.checkCommentTurn(w, r, ws, v, body); !ok {
			return
		}
		if body.Approval == "" {
			h.fail(w, http.StatusConflict, errCommentApproval.Error())
			return
		}
		tasks, err := h.readTasks(r, ws)
		if h.failed(w, err) {
			return
		}
		task, found := findTask(tasks, tid)
		if !found {
			h.fail(w, http.StatusNotFound, store.ErrTaskGone.Error())
			return
		}
		turn.title = task.Title
		words = turn.prompt()
		if usd, ok = h.commentTurnPrice(w, r, turn, words); !ok || h.projectSpendRefused(w, h.checkProjectMonthlyCap(ws.ID, usd)) ||
			h.crewSpendRefused(w, h.checkCrewMonthlyCap(turn.crew, usd)) {
			return
		}
	}
	write := func(tw store.TaskWrite) error {
		all, err := readTasksIn(tw, ws, jobs)
		if err != nil {
			return err
		}
		t, found := findTask(all, tid)
		if !found {
			return store.ErrTaskGone
		}
		thread, err := tw.Events(ws.ID, tid)
		if err != nil {
			return err
		}
		if body.Offer != nil {
			i := slices.IndexFunc(thread, func(e factory.WorkstreamTaskEvent) bool { return e.ID == body.Offer.Event })
			if i < 0 {
				return store.ErrTaskGone
			}
			ev, err = factory.SetOffer(t, thread[i], body.Offer.State, actor, h.taskBy(r, v), now)
			if err != nil {
				return err
			}
			out.Task = t
			if ev.Offer.State == factory.OfferTaken && ev.By.Kind == factory.TaskByAfi && ev.Text == reviseOfferWords {
				if j := slices.IndexFunc(thread, func(e factory.WorkstreamTaskEvent) bool { return e.ID == ev.Offer.ForEvent }); j >= 0 {
					took, asked = &ev, &thread[j]
				}
			}
			return tw.Replace(ws.ID, ev)
		}
		out, err = factory.Note(t, body.TaskNote, actor, by, thread, h.newTaskID("te_"), now)
		if err != nil {
			return err
		}
		if out.Events[0].Kind == factory.TaskEventComment {
			out.Events[0].Mentions = factory.Mentions(out.Events[0].Text, people)
		}
		if turn.agent != "" {
			if t.Title != turn.title {
				return errCommentApproval
			}
			out.Events[0].Agent, out.Events[0].Model = turn.agent, turn.model
		}
		ev = out.Events[0]
		if out.Task.Rev != t.Rev {
			if commentOnly {
				return errWorkstreamNoWrite
			}
			if err := keepTask(tw, out.Task, t.Rev); err != nil {
				return err
			}
		}
		if err := tw.Append(ws.ID, out.Events...); err != nil {
			return err
		}
		// A PERSON WHO COMMENTS FOLLOWS THE TASK (usability walkthrough
		// 2026-12-19, #63): the reply to their comment reaches them. One who
		// follows already keeps their place; the owner does not follow their
		// own task, whose news reaches them anyway (as on a hand-over).
		owner := out.Task.Owner.Kind == factory.TaskOwnerPerson && factory.NormalizeHandle(out.Task.Owner.ID) == factory.NormalizeHandle(ev.By.ID)
		if ev.Kind == factory.TaskEventComment && ev.By.Kind == factory.TaskByPerson && !owner {
			return tw.Follow(ws.ID, tid, ev.By.ID, now)
		}
		return nil
	}
	if turn.agent == "" {
		err = h.config.Store.EditWorkstreamTasks(write)
	} else {
		quote := &provider.QuoteBudget{ID: body.Approval, Model: turn.model}
		err = h.startAgentTurnWith(ws, v, turn.asker, turn.chat, words, "", false, quote, func(p *AgentPersona) error {
			if p == nil || p.ID != turn.agent {
				return errCommentApproval
			}
			approved, err := h.commentQuotes.take(body.Approval, turn, h.clock(), usd)
			if err != nil {
				return err
			}
			quote.USD = approved
			return h.config.Store.EditWorkstreamTasks(write)
		})
		switch {
		case errors.Is(err, errCommentApproval), errors.Is(err, errAgentBusy):
			h.fail(w, http.StatusConflict, err.Error())
			return
		case errors.Is(err, errChatNotHere):
			h.fail(w, http.StatusNotFound, err.Error())
			return
		}
	}
	if h.taskRefused(w, err) {
		return
	}
	h.publishTasks(ws, h.orgActor(r), out.Task)
	if took != nil {
		// Taking Afi's offer hands the comment's words to the work at once:
		// into the run going, or as a revision of the done task.
		h.reviseWith(ws, out.Task, factory.NormalizeHandle(v.Handle), asked.By, asked.Text)
	} else if turn.agent == "" && body.Offer == nil && ev.Kind == factory.TaskEventComment && ev.By.Kind == factory.TaskByPerson {
		h.offerRevision(ws, out.Task, ev)
	}
	if body.Offer == nil && body.Kind == factory.TaskEventRequestNote && body.Decision != "" {
		// A REQUEST THAT CHANGED SHARED WORK IS A DECISION, the asker's: the
		// person the private chat works for.
		who := factory.PersonRef{ID: v.Handle, Name: h.personNames()(v.Handle)}
		if d, ok := factory.RequestDecision(out.Task, body.Decision, who, "dc_"+h.newTaskID("")(), now); ok {
			h.keepDecisions(r, ws.ID, v, []factory.WorkstreamDecision{d})
		}
	}
	status := http.StatusCreated
	if body.Offer != nil {
		status = http.StatusOK
	}
	h.write(w, status, ev)
}

func (h *Handler) startAllWorkstreamTasks(w http.ResponseWriter, r *http.Request) {
	ws, v, ok := h.writablePart(w, r)
	if !ok {
		return
	}
	var body api.TasksStartAll
	if !h.decode(w, r, &body, false) {
		return
	}
	if strings.TrimSpace(body.Group) == "" {
		h.fail(w, http.StatusUnprocessableEntity, "start all names its group")
		return
	}
	// Start all starts every ready agent task of the group the way Start
	// starts one (E2 F7): Afi's, a named agent's and a chat's agent's, each in
	// its own seat, and only a task its doer took says running
	// (workstream_task_wake.go). One its doer cannot take stays up next, and
	// if none could be taken the refusal says why.
	all, err := h.config.Store.WorkstreamTasks(ws.ID)
	if h.taskRefused(w, err) {
		return
	}
	jobs, err := h.workstreamJobs(r, ws)
	if h.failed(w, err) {
		return
	}
	started := []factory.WorkstreamTask{}
	var refused error
	for _, ready := range factory.StartAll(body.Group, all, h.clock().UTC()) {
		if body.IDs != nil && !slices.Contains(body.IDs, ready.ID) {
			continue
		}

		t, err := h.startTask(r, ws, v, jobs, ready.ID)
		if err != nil {
			refused = err
			continue
		}
		started = append(started, t)
	}
	if len(started) == 0 && refused != nil {
		h.taskRefused(w, refused)
		return
	}
	if len(started) > 0 {
		h.recordWorkstream(r, ws.ID, "started tasks", body.Group)
		h.publishTasks(ws, h.orgActor(r), started...)
	}
	nameTasks(h.personNames(), started)
	h.write(w, http.StatusOK, api.WorkstreamTasks{Tasks: h.tasksForClient(r, started)})
}

// startTask marks one ready task running as v, with its doer woken inside the
// same write.
func (h *Handler) startTask(r *http.Request, ws factory.OrgWorkstream, v Viewer, jobs map[int]factory.Item, tid string) (factory.WorkstreamTask, error) {
	running := factory.TaskRunning
	var out factory.TaskChange
	err := h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		all, err := readTasksIn(tw, ws, jobs)
		if err != nil {
			return err
		}
		t, found := findTask(all, tid)
		if !found {
			return store.ErrTaskGone
		}
		out, err = factory.ApplyPatch(t, factory.TaskPatch{State: &running}, taskActor(v, ws), h.taskBy(r, v), all, h.newTaskID("te_"), h.clock().UTC())
		if err != nil {
			return err
		}
		if err := keepTask(tw, out.Task, t.Rev); err != nil {
			return err
		}
		if err := tw.Append(ws.ID, out.Events...); err != nil {
			return err
		}
		return h.wakeRequestedTaskDoer(r, ws, out.Task, v.Handle)
	})
	if err != nil && !wakeRefused(err) {
		h.stopTaskTurn(ws.ID, tid)
	}
	return out.Task, err
}

// rewaitOn is the title of the reopened task o waits on: the one this change
// reopened, or a done one that reopened with it.
func rewaitOn(ch factory.TaskChange, id string) string {
	if on := ch.RewaitOn[id]; on != "" {
		return on
	}
	return ch.Task.Title
}

// taskJob is the Factory job that does t: the job a task stands for, or the
// job its doer names.
func taskJob(t factory.WorkstreamTask) int {
	if n, ok := factory.IsJobTask(t.ID); ok {
		return n
	}
	return t.DoneBy.Job
}
