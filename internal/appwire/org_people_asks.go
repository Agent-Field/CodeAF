package appwire

import (
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgPersonAskSummary advertises a person's open Asks to the viewer.
const FeatureOrgPersonAskSummary = "org.people.ask_summary"

type personAskSummaryParams struct {
	OrgConn
	Person     string `json:"person"`
	Workstream string `json:"workstream,omitempty"`
}

type personAskTarget struct {
	Workstream string `json:"workstream"`
	Task       string `json:"task"`
}

type personAskSummary struct {
	ID      string          `json:"id"`
	Title   string          `json:"title"`
	Target  personAskTarget `json:"target"`
	AskedAt string          `json:"asked_at,omitempty"`
}

type personAskSummaries struct {
	Asks      []personAskSummary `json:"asks"`
	Truncated bool               `json:"truncated,omitempty"`
}

func init() {
	methods[FeatureOrgPersonAskSummary] = typed(func(e Engine, p personAskSummaryParams) (result *personAskSummaries, err error) {
		o, err := factoryOrgOf(e, FeatureOrgPersonAskSummary)
		if err != nil {
			return nil, err
		}
		conn, err := p.id()
		if err != nil {
			return nil, err
		}
		person, err := orgHandle(p.Person)
		if err != nil {
			return nil, err
		}
		if p.Workstream != "" {
			if p.Workstream, err = orgSegment("workstream", p.Workstream); err != nil {
				return nil, err
			}
		}
		ctx, cancel := factoryCall()
		defer cancel()
		ctx, check, err := orgSearchScope(ctx, o, conn)
		if err != nil {
			return nil, err
		}
		defer checkOrgSearchReply(&result, &err, check)
		read := peopleReader(ctx, o, conn, true)
		var me api.Me
		if err := read("/v1/me", "/v1/me", false, &me); err != nil {
			return nil, err
		}
		viewer := factory.NormalizeHandle(me.Handle)
		if viewer == "" {
			return nil, Errorf(CodeForbidden, "sign in as a person to read Asks to you")
		}
		person = factory.NormalizeHandle(person)
		var work api.WorkHome
		if err := read(searchRefRelatedPath(p.Workstream, nil, person), "/v1/work", p.TaskCrewDoer, &work); err != nil {
			return nil, err
		}
		out := &personAskSummaries{Asks: []personAskSummary{}, Truncated: work.Truncated}
		for _, task := range work.Tasks {
			if task.State != factory.TaskNeeds || (p.Workstream != "" && task.WS != p.Workstream) {
				continue
			}
			for _, ask := range factory.OpenAsks(task) {
				if ask.ID == "" || ask.By == nil || ask.By.Kind != factory.TaskByPerson || factory.NormalizeHandle(ask.By.ID) != person {
					continue
				}
				if factory.NormalizeHandle(factory.AskDecider(task, ask).ID) == viewer {
					if len(out.Asks) == 50 {
						out.Truncated = true
						return out, nil
					}
					target := personAskTarget{Workstream: task.WS, Task: task.ID}
					out.Asks = append(out.Asks, personAskSummary{ID: ask.ID, Title: ask.Title, Target: target, AskedAt: ask.AskedAt})
				}
			}
		}
		return out, nil
	})
}
