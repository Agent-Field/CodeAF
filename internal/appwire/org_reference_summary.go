package appwire

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgReferenceSummary advertises compact reads for organization reference cards.
const FeatureOrgReferenceSummary = "org.references.summary"

type orgReferenceParams struct {
	OrgConn
	Kind       string `json:"kind" enum:"task,decision,person,workstream,page,file,library_page,agent,chat,job,message,team"`
	ID         string `json:"id"`
	Workstream string `json:"workstream,omitempty"`
	Task       string `json:"task,omitempty"`
	Chat       string `json:"chat,omitempty"`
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
	Truncated  bool                    `json:"truncated,omitempty"`
	Options    []factory.TaskAskOption `json:"options,omitempty"`
	Progress   *referenceProgress      `json:"progress,omitempty"`
	Repo       string                  `json:"repo,omitempty"`
	Author     string                  `json:"author,omitempty"`
	Excerpt    string                  `json:"excerpt,omitempty"`
}

type referenceProgress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

func init() {
	methods[FeatureOrgReferenceSummary] = typed(readOrgReference)
}

func readOrgReference(e Engine, p orgReferenceParams) (out *orgReferenceSummary, err error) {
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
	ctx, check, err := orgSearchScope(ctx, o, conn)
	if err != nil {
		return nil, err
	}
	defer checkOrgSearchReply(&out, &err, check)
	read := func(path string, out any) error {
		return searchRefRead(ctx, o, conn, path, p.TaskCrewDoer, out)
	}
	out = &orgReferenceSummary{Kind: p.Kind, ID: id, Workstream: p.Workstream}
	missing := Errorf(CodeNotFound, "reference not found")
	switch p.Kind {
	case "person":
		handle, err := orgHandle(id)
		if err != nil {
			return nil, err
		}
		handle = factory.NormalizeHandle(handle)
		people, err := searchOrgPeopleScoped(ctx, o, conn, peopleSearchParams{OrgConn: p.OrgConn, Workstream: p.Workstream, Query: handle}, handle, false)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(people.People, func(row peopleSearchHit) bool { return row.Handle == handle })
		if at < 0 {
			return nil, missing
		}
		person := people.People[at]
		out.Truncated = people.Truncated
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
	case "agent":
		if p.Workstream == "" {
			var list api.OrgAgentList
			if err := read("/v1/agents?ref="+url.QueryEscape(id), &list); err != nil {
				return nil, err
			}
			at := slices.IndexFunc(list.Agents, func(row api.OrgAgent) bool { return row.ID == id })
			if at < 0 {
				return nil, missing
			}
			row := list.Agents[at]
			out.Title, out.UpdatedAt, out.Author = row.Name, row.UpdatedAt, row.Owner
			return out, nil
		}
		path, err := orgWorkstreamPath(p.Workstream)
		if err != nil {
			return nil, err
		}
		var list api.WorkstreamAgentList
		if err := read(path+"/agents?ref="+url.QueryEscape(id), &list); err != nil {
			return nil, err
		}
		at := slices.IndexFunc(list.Agents, func(row api.WorkstreamAgentRow) bool { return row.ID == id })
		if at < 0 {
			return nil, missing
		}
		out.Title, out.Author = list.Agents[at].Name, list.Agents[at].Owner
	case "chat":
		path, err := orgWorkstreamPath(p.Workstream)
		if err != nil {
			return nil, err
		}
		var list api.AgentChatList
		if err := read(path+"/chats?ref="+url.QueryEscape(id), &list); err != nil {
			return nil, err
		}
		for _, row := range list.Chats {
			if row.ID == id {
				out.Title, out.State, out.UpdatedAt = row.Title, row.State, row.UpdatedAt
				return out, nil
			}
		}
		for _, row := range list.Others {
			if row.ID == id {
				out.Title, out.State, out.UpdatedAt, out.Author = row.Title, row.State, row.LastActivity, row.Owner
				return out, nil
			}
		}
		return nil, missing
	case "job":
		jobID, err := strconv.Atoi(id)
		if err != nil || jobID < 1 {
			return nil, Errorf(CodeBadParams, "job reference needs a document id")
		}
		var job api.Job
		if err := read("/v1/jobs/"+strconv.Itoa(jobID), &job); err != nil {
			return nil, err
		}
		out.Title, out.State, out.Repo = job.Title, job.State, job.Repo
		if job.StepsTotal > 0 {
			out.Progress = &referenceProgress{Done: job.StepsDone, Total: job.StepsTotal}
		}
	case "message":
		path, err := orgWorkstreamPath(p.Workstream)
		if err != nil {
			return nil, err
		}
		chat, err := orgChatID(p.Chat)
		if err != nil {
			return nil, err
		}
		seq, err := strconv.Atoi(id)
		if err != nil || seq < 1 {
			return nil, Errorf(CodeBadParams, "message reference needs a positive sequence")
		}
		params := url.Values{"seq": {strconv.Itoa(seq)}}
		if chat != "" {
			params.Set("chat", chat)
		}
		var transcript OrgWorkstreamAgent
		if err := read(path+"/agent?"+params.Encode(), &transcript); err != nil {
			return nil, err
		}
		for _, row := range transcript.Entries {
			if row.Seq == seq && (row.Kind == api.AgentEntryPerson || row.Kind == api.AgentEntryAgent) {
				out.Author, out.UpdatedAt = row.By, row.At
				out.Excerpt = strings.TrimSpace(row.Text)
				if words := []rune(out.Excerpt); len(words) > 480 {
					out.Excerpt = string(words[:480])
				}
				return out, nil
			}
		}
		return nil, missing
	case "team":
		var teams OrgTeams
		if err := read("/v1/teams?ref="+url.QueryEscape(id), &teams); err != nil {
			return nil, err
		}
		at := slices.IndexFunc(teams.Teams, func(row OrgTeam) bool { return row.ID == id })
		if at < 0 {
			return nil, missing
		}
		out.Title, out.UpdatedAt = teams.Teams[at].Name, teams.Teams[at].UpdatedAt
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
			if p.Kind == "decision" {
				taskPath += "?ask=" + url.QueryEscape(id)
			}
			if err := read(taskPath, &task); err != nil {
				return nil, err
			}
			if p.Kind == "task" {
				out.Title, out.State, out.Step, out.Due = task.Title, task.State, task.Step, task.Due
				out.Owner, out.Doer, out.UpdatedAt = &task.Owner, &task.DoneBy, task.UpdatedAt
				if len(task.Checklist) > 0 {
					progress := referenceProgress{Total: len(task.Checklist)}
					for _, item := range task.Checklist {
						if item.Done {
							progress.Done++
						}
					}
					out.Progress = &progress
				}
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
			if err := read(path+"/files?ref="+url.QueryEscape(id), &files); err != nil {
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
		if err := read(path+"?ref="+url.QueryEscape(id), &ws); err != nil {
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
