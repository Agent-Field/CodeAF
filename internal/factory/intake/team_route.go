package intake

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// sendToTeam acts on a rule whose `then.team` names a team: the ticket
// becomes ONE request in that team's intake workstream, received as the team
// says, and the job starts nothing. ONLY A VERIFIED TICKET IS SENT: a
// stranger's words never become a team's work by a rule
// ([factory.Item.RefusesWrite]); that, and a team that takes no requests, is
// refused on the job like any rule that cannot be applied.
func (in *Intake) sendToTeam(ctx context.Context, it factory.Item, r *routing) error {
	team := r.rule.Then.Team
	if it.RefusesWrite() {
		return in.refuse(ctx, it, "routing rule "+r.rule.Name+": only a verified ticket is sent to a team")
	}
	ws, receiver, err := in.st.TeamIntakeTarget(team)
	if errors.Is(err, store.ErrTeamTakesNothing) {
		return in.refuse(ctx, it, "routing rule "+r.rule.Name+": team "+team+" takes no requests")
	}
	if err != nil {
		return err
	}
	if err := in.canStart(ctx, it); errors.Is(err, errMoved) {
		return nil
	} else if err != nil {
		return err
	}
	now := in.now().UTC()
	source := string(it.Origin)
	if source == "" {
		source = "a source"
	}
	from := factory.TaskCameFrom{Kind: factory.TaskByFactory, Name: source, Issue: firstSet(it.SourceRef, it.URL)}
	by := factory.PersonRef{ID: "factory", Name: "Factory"}
	var made factory.WorkstreamTask
	err = in.st.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		all, err := tw.Tasks(ws.ID)
		if err != nil {
			return err
		}
		if store.CountWorkstreamTasks(all) >= factory.TasksMost {
			return errTeamFull
		}
		made, err = factory.RequestTask(ws.ID, newID("tk_", now), factory.TaskRequest{Title: it.Title, Request: it.Body}, by, from, receiver, all, now)
		if err != nil {
			return err
		}
		if err := tw.Put(made, 0); err != nil {
			return err
		}
		return tw.Append(ws.ID, factory.WorkstreamTaskEvent{ID: newID("te_", now), Task: made.ID, At: now.Format("2006-01-02T15:04:05.999999999Z07:00"),
			By: factory.TaskEventBy{Kind: factory.TaskByFactory, ID: by.ID, Name: by.Name}, Kind: factory.TaskEventRequestNote,
			Text: "Sent by routing rule " + r.rule.Name + " from " + source})
	})
	if err != nil {
		if errors.Is(err, errTeamFull) {
			return in.refuse(ctx, it, "routing rule "+r.rule.Name+": team "+team+"'s requests are full")
		}
		return err
	}
	if err := in.st.Update(it.ID, func(cur *factory.Item) error {
		cur.Route, cur.RouteRefused = r.rule.Name, ""
		cur.TeamRequest = &factory.TeamRequested{Team: team, WS: ws.ID, Task: made.ID, At: now}
		return nil
	}); err != nil {
		return err
	}
	_, err = in.opts.Record.Append(ctx, record.Event{Kind: record.Routed, Job: it.ID, Detail: r.reason() + " · sent to " + ws.Name + "'s requests"})
	return err
}

func firstSet(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

var errTeamFull = errors.New("the team's intake workstream is full")

// newID is a task or event id, as the server makes them.
func newID(prefix string, now time.Time) string {
	id, err := cell.NewID(now)
	if err != nil {
		id = fmt.Sprint(now.UnixNano())
	}
	return prefix + id
}
