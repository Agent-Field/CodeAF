package serve

import (
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// WHEN THE PEOPLE OR THE FILES CHANGE UNDER A TASK (Workstreams v5, W2 on W4
// and W5): a person who leaves a workstream hands their open tasks to the
// rules' fallback, else the steward; a change to a file's contents stops the
// running tasks that read it on a question to their owner.

func init() { WorkstreamPeopleRemoved = handTasksOn }

// handTasksOn hands removed people's open tasks, in ws and every workstream
// inside it, to `to`. A Factory task's hand-off is kept as its overlay, as a
// hand-off by hand is. A failure here leaves the people saved and the tasks
// where they were: the save has already happened, and a person can still hand
// each one on by hand.
//
// LEAVING THE PEOPLE LIST IS NOT LOSING THE WORK. removed is who left the
// owner and the shares; a person who can still edit a workstream after the
// save, through a grant to them, to a team they are in, to the whole
// organization or on the workstream it sits in, keeps their tasks in it. The
// Share sheet turns a share into a grant (an end date, an organization's own
// role) by adding the grant first and then taking the share away, and that
// is not anyone leaving. Each workstream is asked on its own, as it now
// stands.
func handTasksOn(h *Handler, r *http.Request, wsIDs []string, removed []string, to string) {
	names := h.personNames()
	by := factory.TaskEventBy{Kind: factory.TaskByPerson, ID: h.orgActor(r), Name: names(h.orgActor(r))}
	if err := h.handTasksAway(h.access(), wsIDs, removed, to, by); err != nil {
		slog.Error("could not hand on the open tasks of people who left", "error", err)
	}
}

// handTasksAway is the one reconciliation every loss of a workstream goes
// through: each of removed who can no longer edit a workstream in wsIDs, as
// acc decides, hands their open tasks in it to `to`, the hand-off said by by.
// Someone who still edits it any other way keeps their work. It is safe to
// run again: a task already handed on belongs to `to`, so a second run
// changes nothing and writes no second hand-off or notice. Every workstream
// is tried; the error joins the ones that failed.
func (h *Handler) handTasksAway(acc *Access, wsIDs []string, removed []string, to string, by factory.TaskEventBy) error {
	if h.config.Store == nil || to == "" || len(removed) == 0 {
		return nil
	}
	name := h.personNames()(to)
	now := acc.time()
	author := ""
	if by.Kind == factory.TaskByPerson {
		author = by.ID
	}
	var failed []error
	for _, id := range wsIDs {
		ws, ok, err := h.config.Store.Workstream(id)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if !ok {
			continue
		}
		gone := map[string]bool{}
		for _, p := range removed {
			if handle := factory.NormalizeHandle(p); !h.viewerWith(handle, acc).canWrite(ws) {
				gone[handle] = true
			}
		}
		if len(gone) == 0 {
			continue
		}
		var handed []factory.WorkstreamTask
		err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
			kept, err := tw.Tasks(id)
			if err != nil {
				return err
			}
			for _, t := range kept {
				next, events, changed := factory.HandOn(t, gone, to, name, by, h.newTaskID("te_"), now)
				if !changed {
					continue
				}
				// A kept row is already a task or a Factory task's overlay: it is
				// put back as it was read, under its own rev.
				if err := tw.Put(next, t.Rev); err != nil {
					return err
				}
				if err := tw.Append(id, events...); err != nil {
					return err
				}
				handed = append(handed, next)
			}
			return nil
		})
		if err != nil {
			failed = append(failed, err)
			continue
		}
		h.publishTasks(ws, author, handed...)
	}
	return errors.Join(failed...)
}

// accessExpiryBy says a hand-off was the server's, when a grant ran out: the
// organization's system principal, as on a grant its policy made.
var accessExpiryBy = factory.TaskEventBy{Kind: factory.TaskBySystem, ID: "organization", Name: "Access expiry"}

// fallbackOf is who takes the open work of someone who can no longer edit ws:
// the rules' fallback, else the steward.
func fallbackOf(ws factory.OrgWorkstream) string {
	if rules := ws.RulesOrDefault(); rules.Fallback != nil && rules.Fallback.ID != "" {
		return rules.Fallback.ID
	}
	return ws.StewardHandle()
}

// LOSING A GRANT IS LOSING THE WORK, AS LOSING A SHARE IS. A grant on a
// project gives edit there and in every project inside it. When one goes,
// removed by someone or past its end, the people it reached are asked again,
// project by project, as a share's people are when they leave it: whoever can
// no longer edit hands their open tasks on; whoever still can, through a
// share, another grant to them, their team or the whole organization, or one
// on the project around it, keeps them.

// handTasksOnGrantsGone reconciles the open tasks under each project grant in
// gone, as acc decides now. remover is who removed them; their tasks go to
// the remover when the remover can still edit the project, else to its
// fallback. A lapse has no remover: the system hands them to the fallback.
func (h *Handler) handTasksOnGrantsGone(acc *Access, gone []acl.Grant, remover string) error {
	if h.config.Store == nil || len(gone) == 0 {
		return nil
	}
	policy := acc.rules()
	reached := map[string]map[string]bool{}
	var order []string
	for _, g := range gone {
		if canonicalGrantRef(g.Resource).Kind != ItemWorkstream {
			continue
		}
		// A grant below edit never let anyone keep a task, so its going takes
		// nothing from anyone.
		if role, ok := policy.Role(g.Role); !ok || !slices.Contains(role.Verbs, acl.VerbEdit) {
			continue
		}
		if reached[g.Resource.ID] == nil {
			reached[g.Resource.ID] = map[string]bool{}
			order = append(order, g.Resource.ID)
		}
		for _, handle := range h.peopleReachedBy(g.Subject) {
			reached[g.Resource.ID][handle] = true
		}
	}
	if len(order) == 0 {
		return nil
	}
	all, err := h.config.Store.Workstreams()
	if err != nil {
		return err
	}
	by := accessExpiryBy
	if remover = factory.NormalizeHandle(remover); remover != "" {
		by = factory.TaskEventBy{Kind: factory.TaskByPerson, ID: remover, Name: h.personNames()(remover)}
	}
	var failed []error
	for _, id := range order {
		ws, ok := all[id]
		if !ok || len(reached[id]) == 0 {
			continue
		}
		people := slices.Sorted(maps.Keys(reached[id]))
		to := fallbackOf(ws)
		if remover != "" && h.viewerWith(remover, acc).canWrite(ws) {
			to = remover
		}
		ids := append([]string{id}, factory.ChildrenOf(all, id)...)
		if err := h.handTasksAway(acc, ids, people, to, by); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// peopleReachedBy is the members a grant's subject names now: the person, the
// team's members, or every member for the whole organization (a guest is not
// one of those).
func (h *Handler) peopleReachedBy(s acl.Subject) []string {
	switch s.Kind {
	case factory.ShareToPerson:
		return []string{factory.NormalizeHandle(s.ID)}
	case factory.ShareToTeam:
		return h.Membership().Members(s.ID)
	case "org":
		var out []string
		for _, m := range h.memberList() {
			if handle := factory.NormalizeHandle(m.Handle); handle != "" && !h.isGuest(handle) {
				out = append(out, handle)
			}
		}
		return out
	}
	return nil
}

// flagTasksOfFile flags the running tasks that read f (its used_by) after
// its contents changed. Read on the server's own authority: the person who
// changed the file need not see every task that read it.
func (h *Handler) flagTasksOfFile(r *http.Request, ws factory.OrgWorkstream, f factory.WorkstreamFile, by string) {
	if h.config.Store == nil || len(f.UsedBy) == 0 {
		return
	}
	used := map[string]bool{}
	for _, id := range f.UsedBy {
		used[id] = true
	}
	jobs, err := h.workstreamJobs(r, ws)
	if err != nil {
		return
	}
	who := factory.TaskEventBy{Kind: factory.TaskByPerson, ID: by, Name: by}
	now := h.clock()
	var flagged []factory.WorkstreamTask
	err = h.config.Store.EditWorkstreamTasks(func(tw store.TaskWrite) error {
		all, err := readTasksIn(tw, ws, jobs)
		if err != nil {
			return err
		}
		for _, t := range all {
			if !used[t.ID] {
				continue
			}
			next, events, changed := factory.FlagForFile(t, f.Name, who, h.newTaskID("te_"), now)
			if !changed {
				continue
			}
			if next.Rev != t.Rev {
				if err := keepTask(tw, next, t.Rev); err != nil {
					return err
				}
				flagged = append(flagged, next)
			}
			if err := tw.Append(ws.ID, events...); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		h.publishTasks(ws, by, flagged...)
	}
}
