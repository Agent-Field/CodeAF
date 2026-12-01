package clientrun

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/directory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phonehistory"
	"github.com/Agent-Field/codeaf/internal/phoneops"
	"github.com/Agent-Field/codeaf/internal/session"
)

type PhoneProject struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Chats []string `json:"chats,omitempty"`
}

type phoneProjectReader interface {
	PhoneProjects([]string) ([]PhoneProject, error)
}

// PhoneFactory is tied to this computer's own Factory in the product adapter.
type PhoneFactory interface {
	PhoneFactoryQueue(context.Context) (api.Queue, error)
	PhoneFactoryJob(context.Context, int) (api.Job, error)
	PhoneFactoryNeeds(context.Context) ([]phonefeed.Row, error)
	PhoneFactoryDecide(context.Context, phoneops.Batch) (phoneops.Result, error)
	PhoneFactoryCreate(context.Context, appwire.FactoryJobCreateParams) (int, error)
	PhoneFactoryControl(context.Context, int, int, string, bool) error
}

type phoneWorkParams struct {
	ID    string `json:"id"`
	Chat  string `json:"chat"`
	After string `json:"after"`
	Limit int    `json:"limit"`
}

type workPage[T any] struct {
	V      int            `json:"v"`
	Rows   []T            `json:"rows"`
	Total  int            `json:"total"`
	Counts map[string]int `json:"counts,omitempty"`
	Next   string         `json:"next,omitempty"`
}

func pageWork[T any](rows []T, id func(T) string, state func(T) string, after string, limit int) workPage[T] {
	slices.SortFunc(rows, func(a, b T) int { return strings.Compare(id(a), id(b)) })
	p := workPage[T]{V: 1, Rows: []T{}, Total: len(rows), Counts: map[string]int{}}
	for _, row := range rows {
		if key := state(row); key != "" {
			p.Counts[key]++
		}
		if id(row) > after && len(p.Rows) <= limit {
			p.Rows = append(p.Rows, row)
		}
	}
	if len(p.Rows) > limit {
		p.Next = id(p.Rows[limit-1])
		p.Rows = p.Rows[:limit]
	}
	return p
}

func (r *Runner) readPhoneWork(c Client, listing directory.Listing, req clientproto.LiveRequest) (any, string) {
	var p phoneWorkParams
	if strictJSON(req.Params, &p) != nil || len(p.ID) > 240 || len(p.Chat) > 240 || len(p.After) > 240 || p.Limit < 0 || p.Limit > 20 {
		return nil, "bad_call"
	}
	if p.Limit == 0 {
		p.Limit = 12
	}
	held := r.held(listing)
	if p.Chat != "" && !slices.Contains(held, p.Chat) {
		return nil, "not_holder"
	}
	_, drive := r.permits(c.ID)
	engine := r.cfg.Engine
	switch req.Method {
	case "phone.projects":
		projects, ok := engine.(phoneProjectReader)
		if !ok {
			return nil, "unavailable"
		}
		rows, err := projects.PhoneProjects(held)
		if err != nil {
			return nil, "failed"
		}
		if p.ID != "" {
			for _, row := range rows {
				if row.ID == p.ID {
					chats := pageWork(row.Chats, func(s string) string { return s }, func(string) string { return "" }, p.After, p.Limit)
					return map[string]any{"v": 1, "project": PhoneProject{ID: row.ID, Title: row.Title}, "chats": chats}, ""
				}
			}
			return nil, "not_holder"
		}
		for i := range rows {
			rows[i].Chats = nil
		}
		return pageWork(rows, func(p PhoneProject) string { return p.ID }, func(PhoneProject) string { return "" }, p.After, p.Limit), ""
	case "phone.tasks":
		if p.Chat == "" {
			return nil, "bad_call"
		}
		if p.ID == "" {
			rows, err := engine.ListTasks(p.Chat)
			if err != nil {
				return nil, "failed"
			}
			rows = slices.DeleteFunc(slices.Clone(rows), func(t appwire.Task) bool { return t.Agent != p.Chat })
			for i := range rows {
				trimPhoneTask(&rows[i])
			}
			return pageWork(rows, func(t appwire.Task) string { return t.ID }, func(t appwire.Task) string { return t.State }, p.After, p.Limit), ""
		}
		task, reason := r.scopedPhoneTask(p.Chat, p.ID)
		if reason != "" {
			return nil, reason
		}
		out := map[string]any{"v": 1, "task": task.Task, "brief": phonefeed.DisplayText(task.Brief, 3000), "result": phonefeed.DisplayText(task.Result, 2000)}
		if talker, ok := engine.(appwire.Talker); ok {
			rows, more, err := talker.TaskEntries(p.ID, p.After, p.Limit)
			if err != nil {
				return nil, "failed"
			}
			page, _ := phonehistory.Entries(projectPhoneEntries(rows), "", "", "", p.Limit)
			if more && len(rows) != 0 {
				page.Next = rows[0].ID
			}
			out["entries"] = page
			if drive {
				out["actions"] = phoneTaskActions(task.Task)
			}
		}
		return out, ""
	case "phone.crews", "phone.crew.log":
		return r.phoneCrews(req.Method, p, held, drive)
	case "phone.factory":
		return r.phoneFactoryRead(p, drive)
	}
	return nil, "method_denied"
}

func phoneTaskActions(task appwire.Task) []string {
	if !task.Proposed {
		switch task.State {
		case "running", "queued", "waiting", "paused":
			if task.Paused {
				return []string{"note", "resume", "stop"}
			}
			// An interrupted task can read as paused without a person holding it.
			if task.State != "paused" {
				return []string{"note", "pause", "stop"}
			}
		}
	}
	return []string{}
}

func phoneTaskState(task appwire.Task) string {
	if task.State == appwire.TaskFailed && task.Ending == string(session.TaskEndingStopped) {
		return "stopped"
	}
	return task.State
}

func trimPhoneTask(t *appwire.Task) {
	t.State = phoneTaskState(*t)
	t.Files = nil
	t.Title = phonefeed.DisplayText(t.Title, 240)
	t.Result = phonefeed.DisplayText(t.Result, 512)
	t.Instructions = phonefeed.DisplayText(t.Instructions, 512)
	t.Line = phonefeed.DisplayText(t.Line, 240)
}

func (r *Runner) scopedPhoneTask(chat, id string) (appwire.TaskPage, string) {
	worker, ok := r.cfg.Engine.(appwire.Worker)
	if !ok {
		return appwire.TaskPage{}, "unavailable"
	}
	page, err := worker.GetTask(id)
	if err != nil || page.Task.Agent != chat || page.Task.ID != id {
		return appwire.TaskPage{}, "not_holder"
	}
	trimPhoneTask(&page.Task)
	return page, ""
}

func phoneCrewHeld(crew appwire.Crew, held []string) bool {
	if crew.Root || crew.FactoryManaged || !slices.Contains(held, crew.Manager) {
		return false
	}
	for _, member := range crew.Members {
		if member.Agent != "" && !slices.Contains(held, member.Agent) {
			return false
		}
	}
	return true
}

func (r *Runner) phoneCrews(method string, p phoneWorkParams, held []string, drive bool) (any, string) {
	crews, ok := r.cfg.Engine.(appwire.Crewer)
	if !ok {
		return nil, "unavailable"
	}
	if p.ID == "" {
		if method != "phone.crews" {
			return nil, "bad_call"
		}
		rows, err := crews.CrewList(false)
		if err != nil {
			return nil, "failed"
		}
		type summary struct {
			ID      string            `json:"id"`
			Title   string            `json:"title"`
			Parent  string            `json:"parent,omitempty"`
			Manager string            `json:"manager"`
			State   string            `json:"state"`
			Members int               `json:"members"`
			Spend   appwire.CrewSpend `json:"spend"`
		}
		var found []summary
		for _, crew := range rows {
			if phoneCrewHeld(crew, held) {
				found = append(found, summary{crew.ID, crew.Name, crew.Parent, crew.Manager, crew.State, len(crew.Members), crew.Spend})
			}
		}
		return pageWork(found, func(c summary) string { return c.ID }, func(c summary) string { return c.State }, p.After, p.Limit), ""
	}
	crew, err := crews.CrewGet(p.ID)
	if err != nil || !phoneCrewHeld(crew, held) {
		return nil, "not_holder"
	}
	if method == "phone.crew.log" {
		lines, next, err := crews.CrewLog(p.ID, p.After, p.Limit)
		if err != nil {
			return nil, "failed"
		}
		for i := range lines {
			lines[i].Text = phonefeed.DisplayText(lines[i].Text, 1000)
			lines[i].Files = nil
		}
		return map[string]any{"v": 1, "rows": lines, "next": next}, ""
	}
	members := slices.Clone(crew.Members)
	for i := range members {
		members[i].Workspace = ""
		members[i].Title = phonefeed.DisplayText(members[i].Title, 240)
		members[i].Line = phonefeed.DisplayText(members[i].Line, 240)
	}
	page := pageWork(members, func(m appwire.CrewMember) string { return m.Agent }, func(m appwire.CrewMember) string { return m.State }, p.After, p.Limit)
	out := map[string]any{"v": 1, "id": crew.ID, "title": crew.Name, "parent": crew.Parent, "manager": crew.Manager,
		"state": crew.State, "spend": crew.Spend, "idle_since": crew.IdleSince, "members": page}
	if drive && crew.ClosedAt == nil {
		out["actions"] = []string{"message", "pause", "resume"}
	}
	return out, ""
}

type phoneJob struct {
	ID        int       `json:"id"`
	Title     string    `json:"title"`
	State     string    `json:"state"`
	Group     string    `json:"group,omitempty"`
	Repo      string    `json:"repo,omitempty"`
	Version   int       `json:"version"`
	StartedAt time.Time `json:"created_at,omitzero"`
	DoneAt    time.Time `json:"done_at,omitzero"`
	Done      int       `json:"steps_done"`
	Total     int       `json:"steps_total"`
	Spent     float64   `json:"spent_usd"`
	Budget    float64   `json:"budget_usd,omitempty"`
	Following bool      `json:"following"`
	Can       *api.Can  `json:"can,omitempty"`
}

func projectPhoneJob(j api.Job, drive bool) phoneJob {
	p := phoneJob{ID: j.ID, Title: phonefeed.DisplayText(j.Title, 240), State: j.State, Group: j.Group, Repo: j.Repo,
		Version: j.Version, StartedAt: j.CreatedAt, DoneAt: j.DoneAt, Done: j.StepsDone, Total: j.StepsTotal,
		Spent: j.LifetimeCost, Budget: j.Budget, Following: j.Following}
	if drive {
		p.Can = &j.Can
	}
	return p
}

func (r *Runner) phoneFactoryRead(p phoneWorkParams, drive bool) (any, string) {
	factory, ok := r.cfg.Engine.(PhoneFactory)
	if !ok {
		return nil, "unavailable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if p.ID != "" {
		id, err := strconv.Atoi(p.ID)
		if err != nil || id < 1 {
			return nil, "bad_call"
		}
		job, err := factory.PhoneFactoryJob(ctx, id)
		if err != nil {
			return nil, "not_holder"
		}
		rows := job.Steps
		start := 0
		if p.After != "" {
			var err error
			start, err = strconv.Atoi(p.After)
			if err != nil || start < 0 || start > len(rows) {
				return nil, "bad_call"
			}
		}
		end := min(start+p.Limit, len(rows))
		type step struct {
			Name       string     `json:"name"`
			State      string     `json:"state"`
			Result     string     `json:"result,omitempty"`
			StartedAt  *time.Time `json:"started_at,omitempty"`
			FinishedAt *time.Time `json:"finished_at,omitempty"`
			Cost       float64    `json:"cost_usd,omitempty"`
		}
		steps := make([]step, 0, end-start)
		for _, row := range rows[start:end] {
			steps = append(steps, step{row.Name, row.State, phonefeed.DisplayText(row.Result, 1000), row.StartedAt, row.At, row.Cost})
		}
		out := map[string]any{"v": 1, "job": projectPhoneJob(job, drive), "steps": steps, "step_total": len(rows)}
		if end < len(rows) {
			out["next"] = strconv.Itoa(end)
		}
		return out, ""
	}
	q, err := factory.PhoneFactoryQueue(ctx)
	if err != nil {
		return nil, "unavailable"
	}
	rows := []phoneJob{}
	for _, job := range q.Jobs {
		if !job.Dismissed {
			rows = append(rows, projectPhoneJob(job, drive))
		}
	}
	return pageWork(rows, func(j phoneJob) string { return strconv.Itoa(j.ID) }, func(j phoneJob) string { return j.State }, p.After, p.Limit), ""
}

type phoneWorkWrite struct {
	Kind     string `json:"kind"`
	Action   string `json:"action"`
	ID       string `json:"id,omitempty"`
	Chat     string `json:"chat,omitempty"`
	Member   string `json:"member,omitempty"`
	Text     string `json:"text,omitempty"`
	Key      string `json:"key"`
	Title    string `json:"title,omitempty"`
	Repo     string `json:"repo,omitempty"`
	Version  int    `json:"version,omitempty"`
	Revision string `json:"revision,omitempty"`
	On       bool   `json:"on,omitempty"`
}

func decodePhoneWork(raw json.RawMessage) (phoneWorkWrite, error) {
	var p phoneWorkWrite
	if strictJSON(raw, &p) != nil || !phoneops.ValidKey(p.Key) || len(p.Title) > 200 || len(p.Text) > 2000 || len(p.Repo) > 240 || len(p.Revision) > 64 || p.Kind != "standing_grant" && p.Revision != "" {
		return p, clientproto.ErrCall
	}
	return p, nil
}

// phoneFactoryMissing identifies the preflight refusal before any Factory write.
func phoneFactoryMissing(err error) *appwire.Error {
	var wire *appwire.Error
	if errors.As(err, &wire) && wire.Code == appwire.CodeFactoryNotServing {
		return wire
	}
	return nil
}

func (r *Runner) dispatchPhoneWork(ctx context.Context, c Client, listing directory.Listing, call clientproto.CallPlain) (phoneops.Result, error) {
	p, err := decodePhoneWork(call.Params)
	if err != nil {
		return phoneops.Result{}, err
	}
	return r.phoneJournal().ApplyTracked(c.ID, p.Key, clientproto.MethodWork, mustJSON(p), func() (phoneops.Result, error) {
		id, reason := r.applyPhoneWork(ctx, listing, c, p)
		out := phoneops.Result{Kind: p.Kind, ID: id, State: "accepted"}
		if reason != "" {
			out.State, out.Reason = "refused", reason
			if reason == "delivery_unknown" {
				out.State = "ambiguous"
			}
		}
		return out, nil
	})
}

func (r *Runner) applyPhoneWork(ctx context.Context, listing directory.Listing, c Client, p phoneWorkWrite) (string, string) {
	watch, drive := r.permits(c.ID)
	if !watch || !drive || !r.isClientActive(c.ID) {
		return "", "method_denied"
	}
	held := r.held(listing)
	engine := r.cfg.Engine
	var err error
	switch p.Kind {
	case "standing_grant":
		return r.revokePhoneStanding(c, p)
	case "task":
		if !slices.Contains(c.Reads, "tasks.list") || p.Chat == "" || !slices.Contains(held, p.Chat) {
			return "", "not_holder"
		}
		if _, reason := r.scopedPhoneTask(p.Chat, p.ID); reason != "" {
			return "", reason
		}
		if r.takeReleased(ctx, listing, p.Chat) != nil {
			return "", "not_holder"
		}
		switch p.Action {
		case "note":
			talker, ok := engine.(appwire.Talker)
			if !ok || strings.TrimSpace(p.Text) == "" {
				return "", "bad_call"
			}
			_, err = talker.NoteTask(p.ID, p.Text, p.Key)
		case "pause", "resume", "stop":
			_, err = appwire.Call(engine, "tasks."+p.Action, mustJSON(appwire.IDParams{ID: p.ID}))
		default:
			return "", "method_denied"
		}
	case "crew":
		if !slices.Contains(c.Reads, "agents.list") {
			return "", "method_denied"
		}
		crews, ok := engine.(appwire.Crewer)
		if !ok {
			return "", "unavailable"
		}
		crew, err := crews.CrewGet(p.ID)
		if err != nil || !phoneCrewHeld(crew, held) {
			return "", "not_holder"
		}
		if !slices.ContainsFunc(crew.Members, func(m appwire.CrewMember) bool { return m.Agent != "" && m.Agent == p.Member }) {
			if p.Action != "message" || p.Member != crew.Manager {
				return "", "not_holder"
			}
		}
		if r.takeReleased(ctx, listing, p.Member) != nil {
			return "", "not_holder"
		}
		switch p.Action {
		case "message":
			if strings.TrimSpace(p.Text) == "" {
				return "", "bad_call"
			}
			_, err = crews.CrewMessage(appwire.CrewMessage{Crew: p.ID, To: p.Member, Text: p.Text, ClientID: p.Key})
		case "pause", "resume":
			_, err = crews.Member(p.Action, appwire.MemberAsk{Crew: p.ID, Agent: p.Member})
		default:
			return "", "method_denied"
		}
		if err != nil {
			return "", "action_refused"
		}
	case "factory_job":
		factory, ok := engine.(PhoneFactory)
		if !ok {
			return "", "unavailable"
		}
		switch p.Action {
		case "create":
			if strings.TrimSpace(p.Title) == "" || p.Repo == "" {
				return "", "bad_call"
			}
			job, err := factory.PhoneFactoryCreate(ctx, appwire.FactoryJobCreateParams{Title: p.Title, Repo: p.Repo, Text: p.Text, Start: "backlog", Key: phonefeed.Revision([]string{c.ID, p.Key})})
			if phoneFactoryMissing(err) != nil {
				return "", appwire.CodeFactoryNotServing
			}
			if err != nil {
				return "", "delivery_unknown"
			}
			return strconv.Itoa(job), ""
		case "pause", "resume", "stop", "follow":
			id, err := strconv.Atoi(p.ID)
			if err != nil || id < 1 || p.Version < 1 && p.Action != "follow" {
				return "", "bad_call"
			}
			if err := factory.PhoneFactoryControl(ctx, id, p.Version, p.Action, p.On); err != nil {
				return "", "action_refused"
			}
		default:
			return "", "method_denied"
		}
	default:
		return "", "method_denied"
	}
	if err != nil {
		return "", "action_refused"
	}
	return p.ID, ""
}
