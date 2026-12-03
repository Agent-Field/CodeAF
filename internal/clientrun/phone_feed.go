package clientrun

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/directory"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

func (r *Runner) personalFeed(c Client, listing directory.Listing, request clientproto.LiveRequest) (any, string) {
	var p phonefeed.Params
	if strictJSON(request.Params, &p) != nil {
		return nil, "bad_call"
	}
	rows, reason := r.personalPhoneRows(c, listing)
	if reason != "" {
		return nil, reason
	}
	method := "needs"
	if request.Method == "phone.changes" {
		method = "changes"
	}
	scope := fmt.Sprintf("%s/%d", c.ID, c.Ver)
	page, err := r.phoneFeed.Read(scope, method, p, rows, r.cfg.Now())
	if err != nil {
		return nil, err.Error()
	}
	return page, ""
}

func (r *Runner) personalPhoneRows(c Client, listing directory.Listing) ([]phonefeed.Row, string) {
	_, drive := r.permits(c.ID)
	held := make(map[string]bool)
	for _, id := range r.held(listing) {
		held[id] = true
	}
	var rows []phonefeed.Row
	if slices.Contains(c.Reads, "inbox.list") {
		inbox, ok := r.cfg.Engine.(appwire.Inboxer)
		if !ok {
			return nil, "unavailable"
		}
		for _, list := range []string{appwire.InboxWaiting, appwire.InboxLater, appwire.InboxDone} {
			items, _, err := inbox.ListInbox(list, "")
			if err != nil {
				return nil, "failed"
			}
			for _, item := range items {
				if !held[item.Ask.Agent] || (item.Answered != nil && item.Answered.Option == appwire.ResolvedNoLongerNeeded) {
					continue
				}
				row := personalDecisionRow(item, drive && slices.Contains(c.Methods, clientproto.MethodDecision))
				row.Revision = r.phoneDecisionRevision(item.ID, item.Ask)
				if item.List != appwire.InboxDone && row.Revision != personalDecisionRevision(item.Ask) {
					row.State, row.Priority, row.Until = appwire.InboxLater, 0, r.decisionMemo(item.ID).Until
				}
				rows = append(rows, row)
			}
		}
	}
	if slices.Contains(c.Reads, "agents.list") {
		agents, err := r.cfg.Engine.ListAgents("")
		if err != nil {
			return nil, "failed"
		}
		for _, agent := range agents {
			if !held[agent.ID] {
				continue
			}
			ref := phonefeed.Ref{Kind: "chat", ID: agent.ID}
			row := phonefeed.Row{ID: "chat:" + agent.ID, Object: ref, Source: ref, Kind: "chat", State: agent.State, Title: phonefeed.DisplayText(agent.Title, 240), At: agent.UpdatedAt, USD: &agent.SpentUSD}
			row.Revision = phonefeed.Revision(row)
			rows = append(rows, row)
		}
	}
	if slices.Contains(c.Reads, "spend.today") {
		spend, err := r.cfg.Engine.SpendToday()
		if err != nil {
			return nil, "failed"
		}
		ref := phonefeed.Ref{Kind: "executor", ID: r.cfg.Signer.Cert().DeviceID()}
		rows = append(rows, phonefeed.Row{ID: "spend:" + ref.ID, Revision: phonefeed.Revision(spend), Object: ref, Source: ref, Kind: "spend", USD: &spend.TodayUSD})
	}
	if slices.Contains(c.Methods, clientproto.MethodWork) {
		if slices.Contains(c.Reads, "tasks.list") {
			for id := range held {
				tasks, err := r.cfg.Engine.ListTasks(id)
				if err != nil && !isAppwireNotFound(err) {
					return nil, "failed"
				}
				for _, task := range tasks {
					if task.Agent != id || task.Dismissed {
						continue
					}
					ref := phonefeed.Ref{Kind: "agent_task", ID: task.ID}
					row := phonefeed.Row{ID: "task:" + task.ID, Kind: "task", Object: ref, Source: phonefeed.Ref{Kind: "chat", ID: id},
						State: phoneTaskState(task), Title: phonefeed.DisplayText(task.Title, 240), At: task.UpdatedAt, USD: task.SpentUSD}
					row.Revision = phonefeed.Revision(struct {
						Row    phonefeed.Row
						Line   string
						Steps  *int
						Paused bool
					}{row, task.Line, task.Steps, task.Paused})
					rows = append(rows, row)
				}
			}
		}
		if crews, ok := r.cfg.Engine.(appwire.Crewer); ok && slices.Contains(c.Reads, "agents.list") {
			teams, err := crews.CrewList(true)
			if err != nil {
				return nil, "failed"
			}
			heldIDs := slices.Collect(maps.Keys(held))
			for _, team := range teams {
				if team.ArchivedAt != nil || !phoneCrewHeld(team, heldIDs) {
					continue
				}
				ref := phonefeed.Ref{Kind: "crew", ID: team.ID}
				row := phonefeed.Row{ID: "crew:" + team.ID, Kind: "crew", Object: ref, Source: ref,
					State: team.State, Title: phonefeed.DisplayText(team.Name, 240)}
				if team.IdleSince != nil {
					row.At = *team.IdleSince
				}
				row.Revision = phonefeed.Revision(struct {
					Row     phonefeed.Row
					Members []appwire.CrewMember
				}{row, team.Members})
				rows = append(rows, row)
			}
		}
	}
	if f, ok := r.cfg.Engine.(PhoneFactory); ok && slices.Contains(c.Methods, clientproto.MethodWork) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if jobs, err := f.PhoneFactoryQueue(ctx); err == nil {
			needs, err := f.PhoneFactoryNeeds(ctx)
			if err != nil {
				return nil, "failed"
			}
			for _, job := range jobs.Jobs {
				if !job.Dismissed {
					id := strconv.Itoa(job.ID)
					ref := phonefeed.Ref{Kind: "factory_job", ID: id}
					row := phonefeed.Row{ID: "job:" + id, Kind: "job", Object: ref, Source: ref, State: job.State,
						Title: phonefeed.DisplayText(job.Title, 240), At: job.CreatedAt, USD: &job.LifetimeCost}
					row.Revision = phonefeed.Revision(projectPhoneJob(job, false))
					rows = append(rows, row)
				}
			}
			for i := range needs {
				if !drive || !slices.Contains(c.Methods, clientproto.MethodDecision) {
					needs[i].Actions, needs[i].Choices, needs[i].ActionBlocks = nil, nil, nil
				} else {
					needs[i].Guards = []string{"face_id"}
				}
			}
			rows = append(rows, needs...)
		} else if !isAppwireNotFound(err) && phoneFactoryMissing(err) == nil {
			return nil, "failed"
		}
	}
	// Sources can change concurrently with collection. Prefer the active copy of
	// a repeated decision until the next read can see the settled Inbox view.
	unique := make(map[string]phonefeed.Row, len(rows))
	for _, row := range rows {
		if _, exists := unique[row.ID]; !exists {
			unique[row.ID] = row
		}
	}
	return slices.Collect(maps.Values(unique)), ""
}

func personalDecisionRevision(ask appwire.Ask) string {
	return phonefeed.Revision(ask)
}

func personalDecisionRow(item appwire.InboxItem, drive bool) phonefeed.Row {
	ask := item.Ask
	obj := phonefeed.Ref{Kind: "chat", ID: ask.Agent}
	row := phonefeed.Row{ID: item.ID, Kind: "decision", Object: obj, Source: obj, State: item.List, At: item.At, Until: ask.ClockUntil,
		Title: phonefeed.DisplayText(ask.Title, 240), Revision: personalDecisionRevision(ask)}
	if ask.Source != nil && ask.Source.Task != "" {
		row.Source = phonefeed.Ref{Kind: "task", ID: ask.Source.Task}
	}
	if item.List == appwire.InboxWaiting {
		row.Priority = 1
		row.BlockingCount = len(ask.HoldingUp)
		if ask.Blocking == nil || *ask.Blocking {
			row.Priority = 2
			row.BlockingCount = max(1, row.BlockingCount)
		}
	}
	if ask.Irreversible {
		row.Guards = []string{"face_id"}
	}
	if ask.Secret != nil {
		row.Guards = append(row.Guards, "secret_input")
	}
	if drive && item.List != appwire.InboxDone && ask.Secret == nil {
		row.Actions = []string{"answer", "snooze"}
		for _, choice := range ask.Options[:min(len(ask.Options), 12)] {
			row.Choices = append(row.Choices, phonefeed.Choice{ID: choice.ID, Label: phonefeed.DisplayText(choice.Label, 96)})
		}
		row.Scopes = slices.Clone(ask.Scopes[:min(len(ask.Scopes), 8)])
	}
	if len(item.Context) > 0 {
		entry := item.Context[len(item.Context)-1]
		if entry.ID != "" {
			row.Evidence = append(row.Evidence, phonefeed.Ref{Kind: "entry", ID: entry.ID})
		}
	}
	return row
}
