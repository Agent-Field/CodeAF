package serve

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// TeamWorkAvailable is set for a standing order's run in a team-owned
// project alone: a weekly status run reads the team's projects through it.
func (d *agentDoor) TeamWorkAvailable() bool { return d.team != "" && d.maker != "" }

// TeamWork reads, read-only, the projects the run's team owns or is shared
// on, keeping only those both the order's maker and the run's starter may
// see. It never reaches a project either person could not open, and writes
// keep the original door's id.
func (d *agentDoor) TeamWork(ctx context.Context) (string, error) {
	if !d.TeamWorkAvailable() {
		return "", errors.New("team work is available only to a standing order's run in a team's project")
	}
	if _, err := d.Workstream(ctx); err != nil {
		return "", err
	}
	all, err := d.h.config.Store.Workstreams()
	if err != nil {
		return "", err
	}
	makerDoor := &agentDoor{h: d.h, id: d.id, asker: d.maker, agent: d.agentID()}
	maker, starter := makerDoor.viewer(), d.viewer()
	ids := teamWorkIDs(all, d.team, maker.canSee, starter.canSee)
	work := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		ws := all[id]
		door := &agentDoor{h: d.h, id: id, asker: d.maker, agent: d.agentID()}
		tasks, err := door.tasks(ctx)
		if err != nil {
			return "", err
		}
		rows := make([]map[string]any, 0, len(tasks))
		for _, task := range tasks {
			rows = append(rows, taskBrief(task))
		}
		work = append(work, map[string]any{"id": id, "name": ws.Name, "purpose": ws.Purpose, "tasks": rows})
	}
	raw, err := json.Marshal(map[string]any{"looking_at": "The team's projects", "team": d.team, "workstreams": work})
	return string(raw), err
}

// teamWorkIDs is the projects team owns or is shared on, live and not
// private, that every one of sees may see, sorted.
func teamWorkIDs(all factory.OrgWorkstreams, team string, sees ...func(factory.OrgWorkstream) bool) []string {
	var ids []string
	for id, ws := range all {
		if ws.Space || ws.Private || ws.ArchivedAt != nil || !teamReaches(ws, team) {
			continue
		}
		seen := true
		for _, see := range sees {
			seen = seen && see(ws)
		}
		if seen {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// teamReaches is whether team owns ws or is among its shares.
func teamReaches(ws factory.OrgWorkstream, team string) bool {
	if team == "" {
		return false
	}
	if ws.Owner.Kind == "team" && ws.Owner.ID == team {
		return true
	}
	for _, s := range ws.Shares {
		if s.Kind == "team" && s.ID == team {
			return true
		}
	}
	return slices.Contains(ws.SharedWith, team)
}
