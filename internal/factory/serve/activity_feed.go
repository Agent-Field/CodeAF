package serve

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (h *Handler) activityViewer(w http.ResponseWriter, r *http.Request) (Viewer, bool) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return Viewer{}, false
	}
	v, err := h.wsViewer(r)
	if h.failed(w, err) {
		return Viewer{}, false
	}
	if v.Handle == "" || v.Agent != nil {
		h.fail(w, http.StatusForbidden, "Sign in to open your activity.")
		return Viewer{}, false
	}
	return v, true
}

func (h *Handler) activityFeed(w http.ResponseWriter, r *http.Request) {
	v, ok := h.activityViewer(w, r)
	if !ok {
		return
	}
	all, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	query := r.URL.Query()
	before, _ := strconv.ParseInt(query.Get("before"), 10, 64)
	if query.Get("before_id") == "" {
		// THE FIRST PAGE BRINGS THE HISTORY UP TO DATE, AND ONLY WRITES WHAT
		// CHANGED. Notices past store.ActivityKeepFor are forgotten, the
		// reader's work is walked for news no write recorded (a Factory job's
		// task is never written, so its news is found only here), and of that
		// only what the history does not hold yet is kept. A reader with no
		// news costs reads and no write.
		floor := h.clock().Add(-store.ActivityKeepFor)
		if _, err := h.config.Store.PruneActivity(floor); h.failed(w, err) {
			return
		}
		// For you's marks age out with the notices they were made on.
		if _, err := h.config.Store.PruneInboxMarks(floor); h.failed(w, err) {
			return
		}
		notices, err := h.taskActivity(r, v, all, floor)
		if h.failed(w, err) {
			return
		}
		kept, err := h.config.Store.ActivityKept(v.Handle)
		if h.failed(w, err) {
			return
		}
		notices = slices.DeleteFunc(notices, func(n factory.ActivityNotice) bool { return kept[n.ID] })
		if len(notices) > 0 && h.failed(w, h.config.Store.ActivityUpdate(v.Handle, factory.ActivityUpdate{Notices: notices})) {
			return
		}
	}
	feed, err := h.config.Store.ActivityFeed(v.Handle, before, query.Get("before_id"))
	if h.failed(w, err) {
		return
	}
	// One read of the canvas index answers for every notice on the page.
	sources := h.hostedCanvasSources()
	for i := range feed.Notices {
		n := &feed.Notices[i]
		// A notice whose source v may no longer open says nothing of it: not
		// its words, its target, nor its id, which names the source; it goes
		// under the row's own id, which a cursor and a read mark accept. One
		// v may open keeps its id, which says what kind of notice it is.
		if !h.activityVisible(r, v, all, sources, n.Target) {
			n.Title, n.Source, n.Preview = "Source unavailable", "", ""
			n.Target = factory.ActivityTarget{}
			n.ID = n.Pub
		}
	}
	h.write(w, http.StatusOK, feed)
}

func (h *Handler) updateActivity(w http.ResponseWriter, r *http.Request) {
	v, ok := h.activityViewer(w, r)
	if !ok {
		return
	}
	var update factory.ActivityUpdate
	if !h.decode(w, r, &update, false) {
		return
	}
	if len(update.Notices) > 200 || len(update.Read) > 512 {
		h.fail(w, http.StatusUnprocessableEntity, "Too many activity updates.")
		return
	}
	all, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	// A notice is dated by its sender. One dated past tomorrow would never
	// age out of the history (store.ActivityKeepFor counts from its date) and
	// would sit above everything real, so it is not kept.
	latest := h.clock().Add(24 * time.Hour).UnixMilli()
	sources := h.hostedCanvasSources()
	for _, n := range update.Notices {
		if n.ID == "" || len(n.ID) > 512 || n.At < 1 || n.At > latest || n.Title == "" || len(n.Title) > 1024 ||
			len(n.Source) > 1024 || len(n.Preview) > 8192 || !h.activityVisible(r, v, all, sources, n.Target) {
			h.fail(w, http.StatusUnprocessableEntity, "The activity source could not be recorded.")
			return
		}
	}
	if h.failed(w, h.config.Store.ActivityUpdate(v.Handle, update)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// activityVisible is whether v may still open what a notice is about. sources
// is the caller's one read of the canvas index, shared by every notice it asks
// about.
func (h *Handler) activityVisible(r *http.Request, v Viewer, all factory.OrgWorkstreams, sources *hostedCanvasSources, target factory.ActivityTarget) bool {
	switch target.Kind {
	case "team":
		return v.Member && v.Teams[target.Object]
	case "task", "file", "workstream":
		ws, ok := all[target.WS]
		if !ok || !v.canSee(ws) {
			return false
		}
		if id, job := factory.IsJobTask(target.Object); target.Kind == "task" && job {
			item, err := h.config.Store.Get(id)
			return err == nil && h.jobWorkstreamID(item) == ws.ID && h.jobReadable(r, item)
		}
		return true
	case "canvas":
		c, ok, err := sources.canvas(target.Object)
		return err == nil && ok && can(hostedWithoutOperator(v), canvasItemIn(c, all[c.Workstream]), acl.VerbView)
	case "chat":
		resource, ok, err := h.config.Store.Resource(store.SessionKind, target.Object)
		if err != nil || !ok {
			return false
		}
		// A hosted chat opens only for a reader who may view every canvas it
		// read from (hosted_canvas.go); its notice follows the same rule.
		return can(hostedWithoutOperator(v), h.resourceItem(resource, all[resource.Parent.ID]), acl.VerbView) &&
			sources.mayRead(v, resource.Resource.ID, resource.Owner.ID)
	default:
		return false
	}
}

// taskActivity is what is news to v across the workstreams they can see, none
// of it dated before floor. ITS COST IS THE WORKSTREAMS, NOT THE TASKS: the
// jobs are read once for every workstream, and each workstream's tasks and the
// comments, posts and results on them are one read each, however many tasks
// it holds.
func (h *Handler) taskActivity(r *http.Request, v Viewer, all factory.OrgWorkstreams, floor time.Time) ([]factory.ActivityNotice, error) {
	var rows []factory.ActivityNotice
	// Only the workstreams this reader is told about are asked for: a job's
	// repository is checked for them and no other (jobsByWorkstream).
	var seen []factory.OrgWorkstream
	for _, ws := range all {
		if !ws.Space && v.canSee(ws) {
			seen = append(seen, ws)
		}
	}
	jobs, err := h.jobsByWorkstream(r, seen)
	if err != nil {
		return nil, err
	}
	for _, ws := range seen {
		// A notice reads no run fact (a task's live run, its place in the
		// queue, whether it starts by itself), so none is filled here.
		tasks, err := h.readTasksWith(ws, jobs[ws.ID])
		if err != nil {
			return nil, err
		}
		h.fillRead(ws, tasks)
		news, err := h.config.Store.WorkstreamTaskEventsOfKind(ws.ID, floor, factory.TaskEventComment, factory.TaskEventPosted, factory.TaskEventMade)
		if err != nil {
			return nil, err
		}
		for _, t := range tasks {
			notice := func(id, title, who, detail, at, sub string) {
				when, err := time.Parse(time.RFC3339Nano, at)
				if err != nil || when.Before(floor) {
					return
				}
				source := ws.Name
				if who != "" {
					source = who + " · " + source
				}
				rows = append(rows, factory.ActivityNotice{ID: "task/" + t.ID + "/" + id, At: when.UnixMilli(), Title: activityText(title, 256), Source: activityText(source, 256), Preview: activityText(detail, 2048),
					Target: factory.ActivityTarget{Kind: "task", WS: ws.ID, Object: t.ID, Sub: sub}})
			}
			if key, by, at, ok := factory.TaskAssignedNotice(t); ok && t.Owner.ID == v.Handle {
				notice(key, "Task assigned to you", by.Name, t.Title, at, "")
			}
			if v.canAnswer(ws) {
				asks := slices.Clone(t.Asks)
				if t.Ask != nil {
					asks = append(asks, *t.Ask)
				}
				for _, a := range asks {
					p := a.Decider
					if (a.CoveredBy == nil || a.CoveredBy.ID != v.Handle) && (p != nil && p.ID != v.Handle || p == nil && t.Owner.ID != v.Handle) {
						continue
					}
					who := t.DoneBy.Name
					if a.By != nil {
						who = a.By.Name
					}
					notice("ask/"+a.ID, a.Title, who, a.Detail, a.AskedAt, a.ID)
				}
			}
			followed := t.Owner.ID == v.Handle || t.CreatedBy.ID == v.Handle
			if followed && t.DoneBy.Kind != factory.TaskByPerson {
				if t.State == factory.TaskFailed {
					notice("run-failed/"+t.UpdatedAt, "Run failed: "+t.Title, t.DoneBy.Name, t.StateReason, t.UpdatedAt, "")
				} else if t.State == factory.TaskDone && len(t.Results) > 0 {
					notice("run-done/"+t.DoneAt, "Result ready", t.DoneBy.Name, t.Title, t.DoneAt, "")
				}
			}
			for _, e := range news[t.ID] {
				switch e.Kind {
				case factory.TaskEventComment, factory.TaskEventPosted:
					if e.By.ID != v.Handle && (slices.Contains(e.Mentions, v.Handle) || t.Owner.ID == v.Handle) {
						title := "New comment on " + t.Title
						if slices.Contains(e.Mentions, v.Handle) {
							title = "You were mentioned in " + t.Title
						}
						notice("event/"+e.ID, title, e.By.Name, e.Text, e.At, e.ID)
					}
				case factory.TaskEventMade:
					if followed {
						notice("event/"+e.ID, "Result ready", e.By.Name, e.Text, e.At, e.ID)
					}

				}
			}
		}
	}
	return rows, nil
}

// keepCanvasOpComments tells the canvas's other readers of the comments v
// wrote in a run of op records.
func (h *Handler) keepCanvasOpComments(c factory.OrgCanvas, v Viewer, ops []json.RawMessage) {
	var marks []canvasMark
	for _, raw := range ops {
		var record struct {
			Actor string `json:"actor"`
			At    string `json:"at"`
			Op    struct {
				Kind string `json:"t"`
				canvasMark
			} `json:"op"`
		}
		if json.Unmarshal(raw, &record) == nil && record.Actor == canvasActor(v) && record.Op.Kind == "mark" {
			record.Op.At = record.At
			marks = append(marks, record.Op.canvasMark)
		}
	}
	h.keepCanvasComments(c, v, marks)
}

// keepCanvasComments writes one notice for each comment or reply among marks
// (canvas_comments.go names the shapes). A thread being resolved and a request
// to write are not news, and neither is a mark with no words.
func (h *Handler) keepCanvasComments(c factory.OrgCanvas, v Viewer, marks []canvasMark) {
	h.keepCanvasCommentsFrom(c, v, h.hostedAuthor(v), marks)
}

// keepCanvasCommentsFrom is keepCanvasComments with the notice's source
// named by the caller: an agent's reply says the agent and the person it
// answered. v, whose window wrote the marks, is not told.
func (h *Handler) keepCanvasCommentsFrom(c factory.OrgCanvas, v Viewer, author string, marks []canvasMark) {
	var notices []factory.ActivityNotice
	for _, mark := range marks {
		part, replied, _ := canvasCommentOf(mark.Shape)
		if mark.ID == "" || part == canvasCommentResolved || part == canvasCommentPending || strings.TrimSpace(mark.Text) == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, mark.At)
		if err != nil {
			at = h.clock()
		}
		title, thread := "New Canvas comment", mark.ID
		if part == canvasCommentReply {
			title, thread = "New Canvas reply", replied
		}
		notices = append(notices, factory.ActivityNotice{
			ID: "canvas/" + c.ID + "/" + mark.ID, At: at.UnixMilli(), Title: title,
			Preview: activityText(strings.TrimSpace(mark.Text), 2048),
			Target:  factory.ActivityTarget{Kind: "canvas", Object: c.ID, Sub: thread},
		})
	}
	if len(notices) == 0 {
		return
	}
	// THE PEOPLE TOLD ARE THE PEOPLE WHO CAN READ THE COMMENT. A comment on a
	// picture try its author has not shared or used is read by that author
	// alone (canvas-core's viewer rule), so nobody else is told of it. What
	// anyone but an author reads is the same, so one reading as nobody in
	// particular answers for every recipient; a reading that fails tells nobody.
	var readable struct {
		Marks []struct {
			ID string `json:"id"`
		} `json:"marks"`
	}
	if err := h.rpc(context.Background(), c.ID, map[string]any{"cmd": "viewer_marks", "viewer": "notice:" + c.ID}, &readable); err != nil {
		slog.Warn("could not read canvas comments for activity", "canvas", c.ID, "error", err)
		return
	}
	notices = slices.DeleteFunc(notices, func(n factory.ActivityNotice) bool {
		return !slices.ContainsFunc(readable.Marks, func(m struct {
			ID string `json:"id"`
		}) bool {
			return m.ID == n.Target.Sub
		})
	})
	if len(notices) == 0 {
		return
	}
	item := h.canvasItem(c)
	var recipients []string
	for _, member := range h.memberList() {
		if member.Handle != v.Handle && can(h.viewerOf(member.Handle), item, acl.VerbView) {
			recipients = append(recipients, member.Handle)
		}
	}
	if len(recipients) == 0 {
		return
	}
	for _, notice := range notices {
		notice.Source = author
		if err := h.config.Store.KeepActivityFor(recipients, notice); err != nil {
			slog.Warn("could not record canvas comment activity", "canvas", c.ID, "error", err)
		}
	}
}

func activityText(s string, limit int) string {
	for len(s) > limit {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}

// Only a new membership tells its recipient. Re-adding after a removal is a new event.
func (h *Handler) keepTeamJoinActivity(r *http.Request, team store.Team, member string) {
	who := h.orgActor(r)
	if member == who {
		return
	}
	now := h.clock().UTC()
	id, err := cell.NewID(now)
	if err == nil {
		err = h.config.Store.KeepActivityFor([]string{member}, factory.ActivityNotice{
			ID: "team/" + team.ID + "/" + id, At: now.UnixMilli(), Title: "Added to " + team.Name,
			Source: h.personNames()(who), Target: factory.ActivityTarget{Kind: "team", Object: team.ID},
		})
	}
	if err != nil {
		slog.Warn("could not record team membership activity", "team", team.ID, "error", err)
	}
}

// A grant is a notification for its recipient even if none of their devices are open.
//
// EACH GRANT IS ITS OWN NEWS. The notice is keyed by the grant, so a share
// taken away and given again is a new unread notice beside the one already
// read, and the same grant told twice is still one. before and after are the
// item without and with g: a recipient g gives nothing they did not already
// hold is not told, so the Share sheet lowering a role or turning a share
// into a grant (the new grant first, then the old one goes) is not news.
func (h *Handler) keepShareActivity(res accessResource, v Viewer, g acl.Grant, before, after acl.Item) {
	target := factory.ActivityTarget{Object: res.item.ID}
	topic := res.label
	switch res.item.Kind {
	case store.SessionKind:
		if !hostedIDForm.MatchString(res.item.ID) {
			return
		}
		target.Kind = "chat"
		if topic == "" {
			topic = "Hosted chat"
		}
	case ItemCanvas:
		target.Kind = "canvas"
		if topic == "" {
			topic = "Canvas"
		}
	case ItemWorkstream:
		target.Kind, target.WS = "workstream", res.item.ID
	default:
		return
	}
	var recipients []string
	switch g.Subject.Kind {
	case "person":
		recipients = []string{g.Subject.ID}
	case "team":
		recipients = h.Membership().Members(g.Subject.ID)
	case "org":
		for _, m := range h.memberList() {
			recipients = append(recipients, m.Handle)
		}
	default:
		return
	}
	recipients = slices.DeleteFunc(recipients, func(id string) bool { return id == "" || id == v.Handle })
	policy, now := v.acc.rules(), v.acc.time()
	recipients = slices.DeleteFunc(recipients, func(id string) bool {
		c := h.viewerOf(id).caller()
		had := policy.Verbs(c, before, now)
		for verb := range policy.Verbs(c, after, now) {
			if !had.Has(verb) {
				return false
			}
		}
		return true
	})
	if target.Kind == "chat" {
		// Nobody is told of a chat they cannot open: one that read a canvas
		// the recipient may not view answers them as no chat at all. The
		// chat's sources, the canvas index and the stored grants are read
		// once for the whole notice, however many people it goes to.
		sources, acc := h.hostedCanvasSources(), h.access()
		recipients = slices.DeleteFunc(recipients, func(id string) bool {
			reader := h.viewerOf(id)
			reader.acc = acc
			return !sources.mayRead(reader, res.item.ID, res.item.Owner.ID)
		})
	}
	if len(recipients) == 0 {
		return
	}
	notice := factory.ActivityNotice{ID: "share/" + target.Kind + "/" + res.item.ID + "/" + g.ID, At: g.CreatedAt.UnixMilli(),
		Title: topic + " shared with you", Source: h.hostedAuthor(v), Target: target}
	if err := h.config.Store.KeepActivityFor(recipients, notice); err != nil {
		slog.Warn("could not record share activity", "resource", res.item.ID, "error", err)
	}
}
