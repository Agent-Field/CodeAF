package appwire

import (
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgReferenceSummary advertises compact reads for organization reference cards.
const FeatureOrgReferenceSummary = "org.references.summary"

type orgReferenceParams struct {
	OrgConn
	Kind       string `json:"kind" enum:"task,decision,person,workstream,page,file,library_page"`
	ID         string `json:"id"`
	Workstream string `json:"workstream,omitempty"`
	Task       string `json:"task,omitempty"`
}

type orgReferenceSummary struct {
	Kind       string                  `json:"kind"`
	ID         string                  `json:"id"`
	Title      string                  `json:"title"`
	Workstream string                  `json:"workstream,omitempty"`
	Task       string                  `json:"task,omitempty"`
	State      string                  `json:"state,omitempty"`
	Step       string                  `json:"step,omitempty"`
	Due        string                  `json:"due,omitempty"`
	Owner      *factory.TaskOwner      `json:"owner,omitempty"`
	Doer       *factory.TaskDoneBy     `json:"doer,omitempty"`
	UpdatedAt  string                  `json:"updated_at,omitempty"`
	UpdatedBy  string                  `json:"updated_by,omitempty"`
	LocalTime  *string                 `json:"local_time,omitempty"`
	OpenAsks   []personRelatedHit      `json:"open_asks,omitempty"`
	Options    []factory.TaskAskOption `json:"options,omitempty"`
}

func init() {
	methods[FeatureOrgReferenceSummary] = typed(readOrgReference)
}

func readOrgReference(e Engine, p orgReferenceParams) (*orgReferenceSummary, error) {
	o, err := factoryOrgOf(e, FeatureOrgReferenceSummary)
	if err != nil {
		return nil, err
	}
	conn, err := p.id()
	if err != nil {
		return nil, err
	}
	id, err := orgSegment("reference", p.ID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := factoryCall()
	defer cancel()
	read := func(path string, out any) error {
		return o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: path, TaskCrewDoer: p.TaskCrewDoer}, out)
	}
	out := &orgReferenceSummary{Kind: p.Kind, ID: id, Workstream: p.Workstream}
	missing := Errorf(CodeNotFound, "reference not found")
	switch p.Kind {
	case "person":
		handle, err := orgHandle(id)
		if err != nil {
			return nil, err
		}
		people, err := searchOrgPeople(e, peopleSearchParams{OrgConn: p.OrgConn, Workstream: p.Workstream, Query: handle})
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(people.People, func(row peopleSearchHit) bool { return row.Handle == handle })
		if at < 0 {
			return nil, missing
		}
		person := people.People[at]
		out.ID, out.Title, out.State, out.LocalTime = person.Handle, person.Name, person.Presence, person.LocalTime
		if out.Title == "" {
			out.Title = person.Handle
		}
		for _, row := range person.Related {
			if row.Kind == "ask" {
				out.OpenAsks = append(out.OpenAsks, row)
			}
		}
	case "library_page":
		var page api.OrgLibraryPage
		if err := read("/v1/library/"+url.PathEscape(id), &page); err != nil {
			return nil, err
		}
		out.Title, out.Workstream, out.UpdatedAt, out.UpdatedBy = page.Title, page.FromWorkstream, page.UpdatedAt, page.By
	case "task", "decision", "workstream", "page", "file":
		wsID := p.Workstream
		if p.Kind == "workstream" {
			wsID = id
		}
		path, err := orgWorkstreamPath(wsID)
		if err != nil {
			return nil, err
		}
		out.Workstream = wsID
		if p.Kind == "task" || p.Kind == "decision" && p.Task != "" {
			taskID := id
			if p.Kind == "decision" {
				taskID = p.Task
			}
			taskPath, err := orgTaskPath(wsID, taskID)
			if err != nil {
				return nil, err
			}
			var task factory.WorkstreamTask
			if err := read(taskPath, &task); err != nil {
				return nil, err
			}
			if p.Kind == "task" {
				out.Title, out.State, out.Step, out.Due = task.Title, task.State, task.Step, task.Due
				out.Owner, out.Doer, out.UpdatedAt = &task.Owner, &task.DoneBy, task.UpdatedAt
				return out, nil
			}
			ask, _, open := factory.FindAsk(task, id)
			if !open || task.State != factory.TaskNeeds {
				return nil, missing
			}
			out.Title, out.State, out.Task = ask.Title, task.State, task.ID
			var me api.Me
			if err := read("/v1/me", &me); err != nil {
				return nil, err
			}
			viewer := factory.NormalizeHandle(me.Handle)
			if viewer == "" || viewer != factory.NormalizeHandle(factory.AskDecider(task, ask).ID) {
				return out, nil
			}
			var ws OrgWorkstream
			if err := read(path, &ws); err != nil {
				return nil, err
			}
			if ws.ArchivedAt == "" && (ws.MyRole == factory.RoleEdit || ws.MyRole == factory.RoleFull) {
				for _, option := range ask.Options {
					if !option.Words {
						out.Options = append(out.Options, option)
					}
				}
			}
			return out, nil
		}
		if p.Kind == "file" {
			var files OrgWorkstreamFiles
			if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: path + "/files", MaxAnswer: orgFileAnswerMost}, &files); err != nil {
				return nil, err
			}
			at := slices.IndexFunc(files.Files, func(row OrgWorkstreamFile) bool { return row.ID == id })
			if at < 0 {
				return nil, missing
			}
			file := files.Files[at]
			out.Title, out.State, out.UpdatedBy = file.Name, file.Kind, file.ChangedBy
			if !file.ChangedAt.IsZero() {
				out.UpdatedAt = file.ChangedAt.Format(time.RFC3339Nano)
			}
			return out, nil
		}
		var ws OrgWorkstream
		if err := read(path, &ws); err != nil {
			return nil, err
		}
		switch p.Kind {
		case "workstream":
			out.Title, out.State, out.UpdatedAt = ws.Name, ws.Stage, ws.UpdatedAt
		case "page":
			at := slices.IndexFunc(ws.Pages, func(row OrgPage) bool { return row.ID == id })
			if at < 0 {
				return nil, missing
			}
			page := ws.Pages[at]
			out.Title, out.State, out.UpdatedAt, out.UpdatedBy = page.Title, page.Kind, page.UpdatedAt, page.UpdatedBy
		case "decision":
			at := slices.IndexFunc(ws.Decisions, func(row OrgDecision) bool { return row.ID == id })
			if at < 0 {
				return nil, missing
			}
			decision := ws.Decisions[at]
			out.Title, out.State, out.UpdatedAt, out.UpdatedBy = decision.Text, decision.State, decision.ChangedAt, decision.By
		}
	default:
		return nil, Errorf(CodeBadParams, "unsupported reference kind")
	}
	return out, nil
}
